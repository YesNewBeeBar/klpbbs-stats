package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"klpbbs-stats/internal/aggregate"
	"klpbbs-stats/internal/forum"
	"klpbbs-stats/internal/model"
	"klpbbs-stats/internal/store"
)

const (
	retryDelay      = 5 * time.Minute
	minPollInterval = 60
	maxPollInterval = 30 * 24 * 3600
)

type Service struct {
	Store    *store.Store
	Scraper  *forum.Scraper
	Now      func() time.Time
	Logger   *slog.Logger
	OnChange func()

	pollMu sync.Mutex
}

type PollOutcome struct {
	Thread    model.Thread     `json:"thread"`
	Snapshot  *model.Snapshot  `json:"snapshot,omitempty"`
	Increment *model.Increment `json:"increment,omitempty"`
}

func New(st *store.Store, scraper *forum.Scraper) *Service {
	if scraper == nil {
		scraper = forum.NewScraper(forum.DefaultBaseURL, nil)
	}
	return &Service{Store: st, Scraper: scraper, Now: time.Now, Logger: slog.Default()}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) AddThread(ctx context.Context, rawURL string) (model.Thread, error) {
	tid, err := forum.ParseThreadURL(rawURL)
	if err != nil {
		return model.Thread{}, err
	}
	settings, err := s.Store.GetSettings(ctx)
	if err != nil {
		return model.Thread{}, err
	}
	now := s.now()
	thread := model.Thread{
		ID:              tid,
		URL:             forum.CanonicalThreadURL(tid),
		IntervalSeconds: settings.DefaultIntervalSeconds,
		Status:          model.StatusPending,
		NextPollAt:      now,
		CreatedAt:       now,
	}
	return s.Store.AddThread(ctx, thread)
}

func (s *Service) DeleteThread(ctx context.Context, tid int64) error {
	return s.Store.DeleteThread(ctx, tid)
}

func (s *Service) UpdateThreadInterval(ctx context.Context, tid int64, intervalSeconds int) error {
	if intervalSeconds < minPollInterval || intervalSeconds > maxPollInterval {
		return fmt.Errorf("轮询间隔必须在 60 秒到 30 天之间")
	}
	return s.Store.UpdateThreadInterval(ctx, tid, intervalSeconds, s.now())
}

func (s *Service) ListThreads(ctx context.Context) ([]model.Thread, error) {
	threads, err := s.Store.ListThreads(ctx)
	if threads == nil {
		threads = []model.Thread{}
	}
	return threads, err
}

func (s *Service) ThreadView(ctx context.Context, tid int64) (model.ThreadView, error) {
	thread, err := s.Store.GetThread(ctx, tid)
	if err != nil {
		return model.ThreadView{}, err
	}
	latest, err := s.Store.GetLatestSnapshot(ctx, tid)
	if err != nil {
		return model.ThreadView{}, err
	}
	inc, err := s.Store.GetLatestIncrement(ctx, tid)
	if err != nil {
		return model.ThreadView{}, err
	}
	return model.ThreadView{Thread: thread, LatestSnapshot: latest, LatestIncrement: inc}, nil
}

func (s *Service) ThreadsWithLatest(ctx context.Context) ([]model.ThreadView, error) {
	threads, err := s.Store.ListThreads(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.ThreadView, 0, len(threads))
	for _, thread := range threads {
		view, err := s.ThreadView(ctx, thread.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

func (s *Service) History(ctx context.Context, tid int64, from, to *time.Time, limit int) ([]model.Snapshot, error) {
	if _, err := s.Store.GetThread(ctx, tid); err != nil {
		return nil, err
	}
	snapshots, err := s.Store.GetSnapshots(ctx, tid, from, to)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(snapshots) > limit {
		snapshots = snapshots[len(snapshots)-limit:]
	}
	if snapshots == nil {
		snapshots = []model.Snapshot{}
	}
	return snapshots, nil
}

func (s *Service) Location(ctx context.Context) (*time.Location, error) {
	settings, err := s.Store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(settings.Timezone)
}

func (s *Service) Increments(ctx context.Context, tid int64, granularity string, from, to *time.Time) ([]model.PeriodIncrement, error) {
	if _, err := s.Store.GetThread(ctx, tid); err != nil {
		return nil, err
	}
	if granularity == "" {
		granularity = model.GranularityDay
	}
	if granularity != model.GranularityPoll && granularity != model.GranularityDay && granularity != model.GranularityWeek && granularity != model.GranularityMonth {
		return nil, fmt.Errorf("不支持的聚合粒度：%s", granularity)
	}
	raw, err := s.Store.GetIncrements(ctx, tid, from, to)
	if err != nil {
		return nil, err
	}
	loc, err := s.Location(ctx)
	if err != nil {
		return nil, err
	}
	out, err := aggregate.Aggregate(raw, granularity, loc, s.now())
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []model.PeriodIncrement{}
	}
	return out, nil
}

// PollThread performs one collection and records either a snapshot or a
// failure. A failed attempt never overwrites the last successful data.
func (s *Service) PollThread(ctx context.Context, tid int64) (PollOutcome, error) {
	s.pollMu.Lock()
	defer s.pollMu.Unlock()

	thread, err := s.Store.GetThread(ctx, tid)
	if err != nil {
		return PollOutcome{}, err
	}
	now := s.now()
	parsed, fetchErr := s.Scraper.Fetch(ctx, tid)
	if fetchErr != nil {
		if ctx.Err() != nil {
			return PollOutcome{}, ctx.Err()
		}
		retryPending := !thread.RetryPending
		nextAt := now.Add(time.Duration(thread.IntervalSeconds) * time.Second)
		if retryPending {
			nextAt = now.Add(retryDelay)
		}
		message := truncate(fetchErr.Error(), 1000)
		if err := s.Store.RecordPollFailure(ctx, tid, now, nextAt, message, retryPending, thread.ConsecutiveFailures+1); err != nil {
			return PollOutcome{}, err
		}
		updated, err := s.Store.GetThread(ctx, tid)
		if err != nil {
			return PollOutcome{}, err
		}
		s.notifyChange()
		return PollOutcome{Thread: updated}, fetchErr
	}

	snap := buildSnapshot(tid, now, parsed)
	base, err := s.baseline(ctx, tid, snap)
	if err != nil {
		return PollOutcome{}, err
	}
	inc := aggregate.ComputeIncrement(snap, base)
	nextAt := now.Add(time.Duration(thread.IntervalSeconds) * time.Second)
	if err := s.Store.SavePollSuccess(ctx, snap, &inc, nextAt, parsed.Title); err != nil {
		return PollOutcome{}, err
	}
	updated, err := s.Store.GetThread(ctx, tid)
	if err != nil {
		return PollOutcome{}, err
	}
	s.notifyChange()
	return PollOutcome{Thread: updated, Snapshot: snap, Increment: &inc}, nil
}

func (s *Service) notifyChange() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

func buildSnapshot(tid int64, capturedAt time.Time, parsed *forum.Parsed) *model.Snapshot {
	total := parsed.DownloadsTotal()
	warnings := append([]string(nil), parsed.Warnings...)
	if parsed.Views == nil {
		warnings = append(warnings, "未找到浏览量")
	}
	if parsed.Replies == nil {
		warnings = append(warnings, "未找到评论量")
	}
	if total == nil {
		warnings = append(warnings, "附件下载合计缺失")
	}
	status := model.StatusOK
	if parsed.Views == nil || parsed.Replies == nil || total == nil {
		status = model.StatusPartial
	}
	attachments := append([]model.Attachment(nil), parsed.Attachments...)
	if attachments == nil {
		attachments = []model.Attachment{}
	}
	return &model.Snapshot{
		ThreadID:       tid,
		CapturedAt:     capturedAt,
		Status:         status,
		Source:         parsed.Source,
		Views:          parsed.Views,
		Replies:        parsed.Replies,
		DownloadsTotal: total,
		Attachments:    attachments,
		Warnings:       dedupeStrings(warnings),
	}
}

func (s *Service) baseline(ctx context.Context, tid int64, snap *model.Snapshot) (aggregate.Baseline, error) {
	views, err := s.Store.LastKnownMetric(ctx, tid, "views")
	if err != nil {
		return aggregate.Baseline{}, err
	}
	replies, err := s.Store.LastKnownMetric(ctx, tid, "replies")
	if err != nil {
		return aggregate.Baseline{}, err
	}
	downloads, err := s.Store.LastKnownMetric(ctx, tid, "downloads_total")
	if err != nil {
		return aggregate.Baseline{}, err
	}
	prevAttachments, hasPrev, err := s.Store.PreviousSnapshotAttachments(ctx, tid)
	if err != nil {
		return aggregate.Baseline{}, err
	}
	lastKnown := map[int64]*int64{}
	for _, a := range snap.Attachments {
		prev, ok := prevAttachments[a.AID]
		if !ok || prev.Downloads != nil {
			continue
		}
		value, err := s.Store.LastKnownAttachmentDownloads(ctx, tid, a.AID)
		if err != nil {
			return aggregate.Baseline{}, err
		}
		lastKnown[a.AID] = value
	}
	return aggregate.Baseline{
		Views:               views,
		Replies:             replies,
		DownloadsTotal:      downloads,
		PreviousAttachments: prevAttachments,
		HasPrevious:         hasPrev,
		AttachmentLastKnown: lastKnown,
	}, nil
}

func (s *Service) PollDue(ctx context.Context) ([]PollOutcome, error) {
	threads, err := s.Store.DueThreads(ctx, s.now())
	if err != nil {
		return nil, err
	}
	outcomes := make([]PollOutcome, 0, len(threads))
	var errs []error
	for i, thread := range threads {
		if ctx.Err() != nil {
			return outcomes, ctx.Err()
		}
		if i > 0 {
			if err := sleepContext(ctx, time.Second); err != nil {
				return outcomes, err
			}
		}
		outcome, err := s.PollThread(ctx, thread.ID)
		outcomes = append(outcomes, outcome)
		if err != nil {
			errs = append(errs, fmt.Errorf("帖子 %d：%w", thread.ID, err))
		}
	}
	return outcomes, errors.Join(errs...)
}

func truncate(s string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes]) + "…"
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
