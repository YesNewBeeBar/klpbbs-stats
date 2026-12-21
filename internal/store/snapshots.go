package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"klpbbs-stats/internal/model"
)

func (s *Store) SavePollSuccess(ctx context.Context, snap *model.Snapshot, inc *model.Increment, nextAt time.Time, title string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	warnings, _ := json.Marshal(snap.Warnings)
	if len(warnings) == 0 {
		warnings = []byte("[]")
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO snapshots(thread_id, captured_at, status, source, views, replies, downloads_total, warnings_json)
VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		snap.ThreadID, formatDBTime(snap.CapturedAt), snap.Status, snap.Source,
		nullInt(snap.Views), nullInt(snap.Replies), nullInt(snap.DownloadsTotal), string(warnings),
	)
	if err != nil {
		return fmt.Errorf("保存快照失败：%w", err)
	}
	snapshotID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	snap.ID = snapshotID
	inc.SnapshotID = snapshotID

	for i, a := range snap.Attachments {
		_, err := tx.ExecContext(ctx, `
INSERT INTO snapshot_attachments(snapshot_id, thread_id, aid, filename, size_text, downloads, position)
VALUES(?, ?, ?, ?, ?, ?, ?)`,
			snapshotID, snap.ThreadID, a.AID, a.Filename, a.SizeText, nullInt(a.Downloads), i,
		)
		if err != nil {
			return fmt.Errorf("保存附件统计失败：%w", err)
		}
	}
	attachJSON, _ := json.Marshal(inc.Attachments)
	if len(attachJSON) == 0 {
		attachJSON = []byte("[]")
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO increments(snapshot_id, thread_id, captured_at, views_delta, replies_delta, downloads_delta, views_raw_change, replies_raw_change, downloads_raw_change, views_anomaly, replies_anomaly, downloads_anomaly, attachments_json)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		snapshotID, snap.ThreadID, formatDBTime(snap.CapturedAt),
		nullInt(inc.ViewsDelta), nullInt(inc.RepliesDelta), nullInt(inc.DownloadsDelta),
		nullInt(inc.ViewsRawChange), nullInt(inc.RepliesRawChange), nullInt(inc.DownloadsRawChange),
		boolInt(inc.ViewsAnomaly), boolInt(inc.RepliesAnomaly), boolInt(inc.DownloadsAnomaly), string(attachJSON),
	)
	if err != nil {
		return fmt.Errorf("保存增量失败：%w", err)
	}
	_, err = tx.ExecContext(ctx, `
UPDATE threads SET
	title = CASE WHEN ? <> '' THEN ? ELSE title END,
	status = ?,
	last_attempt_at = ?,
	last_success_at = ?,
	last_error = '',
	consecutive_failures = 0,
	retry_pending = 0,
	next_poll_at = ?
WHERE id = ?`,
		title, title, snap.Status, formatDBTime(snap.CapturedAt), formatDBTime(snap.CapturedAt), formatDBTime(nextAt), snap.ThreadID,
	)
	if err != nil {
		return fmt.Errorf("更新帖子状态失败：%w", err)
	}
	return tx.Commit()
}

func (s *Store) RecordPollFailure(ctx context.Context, tid int64, at, nextAt time.Time, message string, retryPending bool, consecutiveFailures int) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE threads SET status=?, last_attempt_at=?, last_error=?, consecutive_failures=?, retry_pending=?, next_poll_at=? WHERE id=?`,
		model.StatusError, formatDBTime(at), message, consecutiveFailures, boolInt(retryPending), formatDBTime(nextAt), tid,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetLatestSnapshot(ctx context.Context, tid int64) (*model.Snapshot, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, thread_id, captured_at, status, source, views, replies, downloads_total, warnings_json FROM snapshots WHERE thread_id=? ORDER BY captured_at DESC, id DESC LIMIT 1`, tid)
	snap, err := scanSnapshot(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	attachments, err := s.snapshotAttachments(ctx, []int64{snap.ID})
	if err != nil {
		return nil, err
	}
	snap.Attachments = attachments[snap.ID]
	return &snap, nil
}

func (s *Store) GetSnapshots(ctx context.Context, tid int64, from, to *time.Time) ([]model.Snapshot, error) {
	query := `SELECT id, thread_id, captured_at, status, source, views, replies, downloads_total, warnings_json FROM snapshots WHERE thread_id=?`
	args := []any{tid}
	if from != nil {
		query += ` AND captured_at >= ?`
		args = append(args, formatDBTime(*from))
	}
	if to != nil {
		query += ` AND captured_at < ?`
		args = append(args, formatDBTime(*to))
	}
	query += ` ORDER BY captured_at ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var snapshots []model.Snapshot
	var ids []int64
	for rows.Next() {
		snap, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snap)
		ids = append(ids, snap.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(snapshots) == 0 {
		return []model.Snapshot{}, nil
	}
	attachments, err := s.snapshotAttachments(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range snapshots {
		snapshots[i].Attachments = attachments[snapshots[i].ID]
		if snapshots[i].Attachments == nil {
			snapshots[i].Attachments = []model.Attachment{}
		}
	}
	return snapshots, nil
}

func (s *Store) snapshotAttachments(ctx context.Context, snapshotIDs []int64) (map[int64][]model.Attachment, error) {
	result := map[int64][]model.Attachment{}
	if len(snapshotIDs) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(snapshotIDs))
	args := make([]any, len(snapshotIDs))
	for i, id := range snapshotIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	query := `SELECT snapshot_id, aid, filename, size_text, downloads FROM snapshot_attachments WHERE snapshot_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY snapshot_id ASC, position ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var snapshotID int64
		var a model.Attachment
		var downloads sql.NullInt64
		if err := rows.Scan(&snapshotID, &a.AID, &a.Filename, &a.SizeText, &downloads); err != nil {
			return nil, err
		}
		a.Downloads = nullIntPtr(downloads)
		result[snapshotID] = append(result[snapshotID], a)
	}
	return result, rows.Err()
}

func scanSnapshot(row scanner) (model.Snapshot, error) {
	var snap model.Snapshot
	var captured string
	var views, replies, downloads sql.NullInt64
	var warningsJSON string
	err := row.Scan(&snap.ID, &snap.ThreadID, &captured, &snap.Status, &snap.Source, &views, &replies, &downloads, &warningsJSON)
	if err != nil {
		return snap, err
	}
	snap.CapturedAt = parseDBTime(captured)
	snap.Views = nullIntPtr(views)
	snap.Replies = nullIntPtr(replies)
	snap.DownloadsTotal = nullIntPtr(downloads)
	_ = json.Unmarshal([]byte(warningsJSON), &snap.Warnings)
	snap.Attachments = []model.Attachment{}
	return snap, nil
}

func (s *Store) GetIncrements(ctx context.Context, tid int64, from, to *time.Time) ([]model.Increment, error) {
	query := `SELECT snapshot_id, thread_id, captured_at, views_delta, replies_delta, downloads_delta, views_raw_change, replies_raw_change, downloads_raw_change, views_anomaly, replies_anomaly, downloads_anomaly, attachments_json FROM increments WHERE thread_id=?`
	args := []any{tid}
	if from != nil {
		query += ` AND captured_at >= ?`
		args = append(args, formatDBTime(*from))
	}
	if to != nil {
		query += ` AND captured_at < ?`
		args = append(args, formatDBTime(*to))
	}
	query += ` ORDER BY captured_at ASC, snapshot_id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var increments []model.Increment
	for rows.Next() {
		inc, err := scanIncrement(rows)
		if err != nil {
			return nil, err
		}
		increments = append(increments, inc)
	}
	return increments, rows.Err()
}

func (s *Store) GetLatestIncrement(ctx context.Context, tid int64) (*model.Increment, error) {
	row := s.db.QueryRowContext(ctx, `SELECT snapshot_id, thread_id, captured_at, views_delta, replies_delta, downloads_delta, views_raw_change, replies_raw_change, downloads_raw_change, views_anomaly, replies_anomaly, downloads_anomaly, attachments_json FROM increments WHERE thread_id=? ORDER BY captured_at DESC, snapshot_id DESC LIMIT 1`, tid)
	inc, err := scanIncrement(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &inc, nil
}

func scanIncrement(row scanner) (model.Increment, error) {
	var inc model.Increment
	var captured, attachmentsJSON string
	var viewsDelta, repliesDelta, downloadsDelta sql.NullInt64
	var viewsRaw, repliesRaw, downloadsRaw sql.NullInt64
	var viewsAnomaly, repliesAnomaly, downloadsAnomaly int
	err := row.Scan(&inc.SnapshotID, &inc.ThreadID, &captured,
		&viewsDelta, &repliesDelta, &downloadsDelta,
		&viewsRaw, &repliesRaw, &downloadsRaw,
		&viewsAnomaly, &repliesAnomaly, &downloadsAnomaly, &attachmentsJSON)
	if err != nil {
		return inc, err
	}
	inc.CapturedAt = parseDBTime(captured)
	inc.ViewsDelta = nullIntPtr(viewsDelta)
	inc.RepliesDelta = nullIntPtr(repliesDelta)
	inc.DownloadsDelta = nullIntPtr(downloadsDelta)
	inc.ViewsRawChange = nullIntPtr(viewsRaw)
	inc.RepliesRawChange = nullIntPtr(repliesRaw)
	inc.DownloadsRawChange = nullIntPtr(downloadsRaw)
	inc.ViewsAnomaly = viewsAnomaly != 0
	inc.RepliesAnomaly = repliesAnomaly != 0
	inc.DownloadsAnomaly = downloadsAnomaly != 0
	_ = json.Unmarshal([]byte(attachmentsJSON), &inc.Attachments)
	return inc, nil
}

// LastKnownMetric returns the most recent non-null value for views, replies
// or downloads_total. A missing observation therefore never becomes a baseline.
func (s *Store) LastKnownMetric(ctx context.Context, tid int64, metric string) (*int64, error) {
	column, ok := map[string]string{
		"views":           "views",
		"replies":         "replies",
		"downloads_total": "downloads_total",
	}[metric]
	if !ok {
		return nil, fmt.Errorf("未知指标：%s", metric)
	}
	var value sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT `+column+` FROM snapshots WHERE thread_id=? AND `+column+` IS NOT NULL ORDER BY captured_at DESC, id DESC LIMIT 1`, tid).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return nullIntPtr(value), nil
}

func (s *Store) PreviousSnapshotAttachments(ctx context.Context, tid int64) (map[int64]model.Attachment, bool, error) {
	var snapshotID int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM snapshots WHERE thread_id=? ORDER BY captured_at DESC, id DESC LIMIT 1`, tid).Scan(&snapshotID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT aid, filename, size_text, downloads FROM snapshot_attachments WHERE snapshot_id=? ORDER BY position ASC`, snapshotID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	result := map[int64]model.Attachment{}
	for rows.Next() {
		var a model.Attachment
		var downloads sql.NullInt64
		if err := rows.Scan(&a.AID, &a.Filename, &a.SizeText, &downloads); err != nil {
			return nil, false, err
		}
		a.Downloads = nullIntPtr(downloads)
		result[a.AID] = a
	}
	return result, true, rows.Err()
}

func (s *Store) LastKnownAttachmentDownloads(ctx context.Context, tid, aid int64) (*int64, error) {
	var value sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT downloads FROM snapshot_attachments WHERE thread_id=? AND aid=? AND downloads IS NOT NULL ORDER BY snapshot_id DESC LIMIT 1`, tid, aid).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return nullIntPtr(value), nil
}

func (s *Store) CreateToken(ctx context.Context, name string, now time.Time) (string, model.Token, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", model.Token{}, fmt.Errorf("Key 名称不能为空")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", model.Token{}, err
	}
	raw := "klp_" + base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	hash := hex.EncodeToString(sum[:])
	prefix := raw[:12]
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_tokens(name, token_hash, prefix, created_at) VALUES(?, ?, ?, ?)`, name, hash, prefix, formatDBTime(now))
	if err != nil {
		return "", model.Token{}, err
	}
	id, _ := res.LastInsertId()
	return raw, model.Token{ID: id, Name: name, Prefix: prefix, CreatedAt: now.UTC()}, nil
}

func (s *Store) ListTokens(ctx context.Context) ([]model.Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, prefix, created_at, last_used_at, revoked_at FROM api_tokens ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tokens []model.Token
	for rows.Next() {
		var t model.Token
		var created string
		var lastUsed, revoked sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &created, &lastUsed, &revoked); err != nil {
			return nil, err
		}
		t.CreatedAt = parseDBTime(created)
		t.LastUsedAt = parseNullDBTime(lastUsed)
		t.RevokedAt = parseNullDBTime(revoked)
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

func (s *Store) RevokeToken(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, formatDBTime(now), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ValidateToken(ctx context.Context, raw string, now time.Time) (model.Token, bool, error) {
	var t model.Token
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return t, false, nil
	}
	sum := sha256.Sum256([]byte(raw))
	hash := hex.EncodeToString(sum[:])
	var created string
	var lastUsed sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, name, prefix, created_at, last_used_at FROM api_tokens WHERE token_hash=? AND revoked_at IS NULL`, hash).Scan(&t.ID, &t.Name, &t.Prefix, &created, &lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	t.CreatedAt = parseDBTime(created)
	t.LastUsedAt = parseNullDBTime(lastUsed)
	if _, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=? WHERE id=?`, formatDBTime(now), t.ID); err != nil {
		return t, false, err
	}
	return t, true, nil
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullIntPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}
