package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"klpbbs-stats/internal/model"
)

var (
	ErrNotFound       = errors.New("记录不存在")
	ErrAlreadyTracked = errors.New("该帖子已在跟踪列表中")
)

const dbTimeLayout = "2006-01-02T15:04:05.000000000Z"

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("数据库路径不能为空")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录失败：%w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败：%w", err)
	}
	// A single connection keeps SQLite writes serialized and makes PRAGMAs
	// apply to every statement; the workload is one poller plus read-only API.
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("初始化数据库失败：%w", err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.ensureDefaultSettings(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS threads (
	id INTEGER PRIMARY KEY,
	url TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	interval_seconds INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	last_attempt_at TEXT,
	last_success_at TEXT,
	last_error TEXT NOT NULL DEFAULT '',
	consecutive_failures INTEGER NOT NULL DEFAULT 0,
	retry_pending INTEGER NOT NULL DEFAULT 0,
	next_poll_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	thread_id INTEGER NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
	captured_at TEXT NOT NULL,
	status TEXT NOT NULL,
	source TEXT NOT NULL,
	views INTEGER,
	replies INTEGER,
	downloads_total INTEGER,
	warnings_json TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS idx_snapshots_thread_time ON snapshots(thread_id, captured_at);
CREATE TABLE IF NOT EXISTS snapshot_attachments (
	snapshot_id INTEGER NOT NULL REFERENCES snapshots(id) ON DELETE CASCADE,
	thread_id INTEGER NOT NULL,
	aid INTEGER NOT NULL,
	filename TEXT NOT NULL,
	size_text TEXT NOT NULL DEFAULT '',
	downloads INTEGER,
	position INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(snapshot_id, aid)
);
CREATE INDEX IF NOT EXISTS idx_sa_thread_aid ON snapshot_attachments(thread_id, aid, snapshot_id);
CREATE TABLE IF NOT EXISTS increments (
	snapshot_id INTEGER PRIMARY KEY REFERENCES snapshots(id) ON DELETE CASCADE,
	thread_id INTEGER NOT NULL,
	captured_at TEXT NOT NULL,
	views_delta INTEGER,
	replies_delta INTEGER,
	downloads_delta INTEGER,
	views_raw_change INTEGER,
	replies_raw_change INTEGER,
	downloads_raw_change INTEGER,
	views_anomaly INTEGER NOT NULL DEFAULT 0,
	replies_anomaly INTEGER NOT NULL DEFAULT 0,
	downloads_anomaly INTEGER NOT NULL DEFAULT 0,
	attachments_json TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS idx_increments_thread_time ON increments(thread_id, captured_at);
CREATE TABLE IF NOT EXISTS api_tokens (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	prefix TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_used_at TEXT,
	revoked_at TEXT
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("初始化数据库表失败：%w", err)
	}
	return nil
}

func (s *Store) ensureDefaultSettings() error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO settings(key, value) VALUES('app', ?)`, mustJSON(model.DefaultSettings()))
	if err != nil {
		return fmt.Errorf("初始化设置失败：%w", err)
	}
	return nil
}

func (s *Store) GetSettings(ctx context.Context) (model.Settings, error) {
	settings := model.DefaultSettings()
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='app'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return settings, fmt.Errorf("解析设置失败：%w", err)
	}
	return settings, nil
}

func (s *Store) SaveSettings(ctx context.Context, settings model.Settings) error {
	if settings.DefaultIntervalSeconds < 60 || settings.DefaultIntervalSeconds > 30*24*3600 {
		return fmt.Errorf("默认轮询间隔必须在 60 秒到 30 天之间")
	}
	if _, err := time.LoadLocation(settings.Timezone); err != nil {
		return fmt.Errorf("时区无效：%s", settings.Timezone)
	}
	if strings.TrimSpace(settings.APIListen) == "" {
		return fmt.Errorf("API 监听地址不能为空")
	}
	if settings.APIRateLimitPerMinute < 0 {
		return fmt.Errorf("每分钟请求上限不能为负数")
	}
	if strings.TrimSpace(settings.APIAllowOrigins) == "" {
		settings.APIAllowOrigins = "*"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES('app', ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, mustJSON(settings))
	if err != nil {
		return fmt.Errorf("保存设置失败：%w", err)
	}
	return nil
}

func (s *Store) AddThread(ctx context.Context, thread model.Thread) (model.Thread, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM threads WHERE id=?`, thread.ID).Scan(&exists)
	if err != nil {
		return thread, err
	}
	if exists > 0 {
		return thread, ErrAlreadyTracked
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO threads(id, url, title, interval_seconds, status, last_attempt_at, last_success_at, last_error, consecutive_failures, retry_pending, next_poll_at, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		thread.ID, thread.URL, thread.Title, thread.IntervalSeconds, thread.Status,
		nullTime(thread.LastAttemptAt), nullTime(thread.LastSuccessAt), thread.LastError,
		thread.ConsecutiveFailures, boolInt(thread.RetryPending), formatDBTime(thread.NextPollAt), formatDBTime(thread.CreatedAt),
	)
	if err != nil {
		return thread, fmt.Errorf("添加帖子失败：%w", err)
	}
	return s.GetThread(ctx, thread.ID)
}

func (s *Store) GetThread(ctx context.Context, tid int64) (model.Thread, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, url, title, interval_seconds, status, last_attempt_at, last_success_at, last_error, consecutive_failures, retry_pending, next_poll_at, created_at FROM threads WHERE id=?`, tid)
	return scanThread(row)
}

func (s *Store) ListThreads(ctx context.Context) ([]model.Thread, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, url, title, interval_seconds, status, last_attempt_at, last_success_at, last_error, consecutive_failures, retry_pending, next_poll_at, created_at FROM threads ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var threads []model.Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		threads = append(threads, t)
	}
	return threads, rows.Err()
}

func (s *Store) DeleteThread(ctx context.Context, tid int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM threads WHERE id=?`, tid)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateThreadInterval(ctx context.Context, tid int64, intervalSeconds int, now time.Time) error {
	if intervalSeconds < 60 || intervalSeconds > 30*24*3600 {
		return fmt.Errorf("轮询间隔必须在 60 秒到 30 天之间")
	}
	threshold := formatDBTime(now.Add(time.Duration(intervalSeconds) * time.Second))
	res, err := s.db.ExecContext(ctx, `UPDATE threads SET interval_seconds=?, next_poll_at=CASE WHEN next_poll_at > ? THEN ? ELSE next_poll_at END WHERE id=?`, intervalSeconds, threshold, threshold, tid)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DueThreads(ctx context.Context, now time.Time) ([]model.Thread, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, url, title, interval_seconds, status, last_attempt_at, last_success_at, last_error, consecutive_failures, retry_pending, next_poll_at, created_at FROM threads WHERE next_poll_at <= ? ORDER BY next_poll_at ASC, id ASC`, formatDBTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var threads []model.Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, err
		}
		threads = append(threads, t)
	}
	return threads, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanThread(row scanner) (model.Thread, error) {
	var t model.Thread
	var lastAttempt, lastSuccess, nextPoll, created sql.NullString
	var retryPending int
	err := row.Scan(&t.ID, &t.URL, &t.Title, &t.IntervalSeconds, &t.Status, &lastAttempt, &lastSuccess, &t.LastError, &t.ConsecutiveFailures, &retryPending, &nextPoll, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	t.LastAttemptAt = parseNullDBTime(lastAttempt)
	t.LastSuccessAt = parseNullDBTime(lastSuccess)
	t.RetryPending = retryPending != 0
	t.NextPollAt = parseDBTime(nextPoll.String)
	t.CreatedAt = parseDBTime(created.String)
	return t, nil
}

func formatDBTime(t time.Time) string {
	return t.UTC().Format(dbTimeLayout)
}

func parseDBTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(dbTimeLayout, s)
	if err != nil {
		// RFC3339Nano accepts rows written by tools or older builds.
		t, _ = time.Parse(time.RFC3339Nano, s)
	}
	return t.UTC()
}

func parseNullDBTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := parseDBTime(v.String)
	return &t
}

func nullTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return formatDBTime(*t)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
