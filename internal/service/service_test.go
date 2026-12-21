package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"klpbbs-stats/internal/forum"
	"klpbbs-stats/internal/model"
	"klpbbs-stats/internal/store"
)

type forumFixture struct {
	views, replies, downloads int64
	fail                      bool
}

func (f *forumFixture) page() string {
	return fmt.Sprintf(`<!doctype html><html><head><meta property="og:title" content="测试帖子" /></head><body>
<span class="f_c y">%d回复&nbsp;&nbsp;&nbsp;%d阅读</span>
<div class="comiis_postlist">
  <div class="comiis_attach"><a href="forum.php?mod=attachment&amp;aid=MjU1NzY5fDg0Y2Q3NTUyfDE3OTc4NDQwOTR8MHwyODAxMw%%3D%%3D&amp;mobile=2">
    <p class="attach_tit"><span class="f_ok">fixture.mcaddon</span></p>
    <p class="attach_size f_c">1.00 MB , 下载次数: %d</p></a></div>
</div></body></html>`, f.replies, f.views, f.downloads)
}

func newTestService(t *testing.T, fixture *forumFixture) (*Service, func()) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fixture.fail {
			http.Error(w, "blocked", http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, fixture.page())
	}))
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	svc := New(st, forum.NewScraper(server.URL, server.Client()))
	svc.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	cleanup := func() {
		_ = st.Close()
		server.Close()
	}
	return svc, cleanup
}

func TestServicePollLifecycle(t *testing.T) {
	ctx := context.Background()
	fixture := &forumFixture{views: 100, replies: 10, downloads: 15}
	svc, cleanup := newTestService(t, fixture)
	defer cleanup()
	now := time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }

	thread, err := svc.AddThread(ctx, "https://klpbbs.com/thread-12345-1-1.html")
	if err != nil {
		t.Fatalf("AddThread: %v", err)
	}
	if thread.ID != 12345 || thread.Status != model.StatusPending || !thread.NextPollAt.Equal(now) {
		t.Fatalf("unexpected new thread: %+v", thread)
	}
	if _, err := svc.AddThread(ctx, "https://klpbbs.com/thread-12345-1-1.html"); !errors.Is(err, store.ErrAlreadyTracked) {
		t.Fatalf("duplicate add error = %v", err)
	}
	if _, err := svc.AddThread(ctx, "https://example.com/thread-1-1-1.html"); err == nil {
		t.Fatalf("expected invalid host error")
	}

	first, err := svc.PollThread(ctx, 12345)
	if err != nil {
		t.Fatalf("first poll: %v", err)
	}
	if first.Thread.Status != model.StatusOK || first.Snapshot == nil || *first.Snapshot.Views != 100 || *first.Snapshot.DownloadsTotal != 15 {
		t.Fatalf("first poll outcome = %+v", first)
	}
	if first.Increment == nil || *first.Increment.ViewsDelta != 0 || *first.Increment.DownloadsDelta != 0 || !first.Increment.Attachments[0].Baseline {
		t.Fatalf("first increment should be baseline: %+v", first.Increment)
	}
	if !first.Thread.NextPollAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("next poll = %v", first.Thread.NextPollAt)
	}

	now = now.Add(time.Hour)
	fixture.views, fixture.replies, fixture.downloads = 130, 12, 20
	second, err := svc.PollThread(ctx, 12345)
	if err != nil {
		t.Fatalf("second poll: %v", err)
	}
	if *second.Increment.ViewsDelta != 30 || *second.Increment.RepliesDelta != 2 || *second.Increment.DownloadsDelta != 5 {
		t.Fatalf("second increment = %+v", second.Increment)
	}

	now = now.Add(time.Hour)
	fixture.views, fixture.replies, fixture.downloads = 120, 12, 18
	third, err := svc.PollThread(ctx, 12345)
	if err != nil {
		t.Fatalf("third poll: %v", err)
	}
	if !third.Increment.ViewsAnomaly || *third.Increment.ViewsDelta != 0 || *third.Increment.ViewsRawChange != -10 {
		t.Fatalf("views decrease = %+v", third.Increment)
	}
	if !third.Increment.DownloadsAnomaly || *third.Increment.DownloadsDelta != 0 {
		t.Fatalf("downloads decrease = %+v", third.Increment)
	}

	now = now.Add(time.Hour)
	fixture.fail = true
	failed, err := svc.PollThread(ctx, 12345)
	if err == nil {
		t.Fatalf("expected poll error")
	}
	if failed.Thread.Status != model.StatusError || !strings.Contains(failed.Thread.LastError, "HTTP 403") {
		t.Fatalf("failed thread = %+v", failed.Thread)
	}
	if !failed.Thread.NextPollAt.Equal(now.Add(5*time.Minute)) || !failed.Thread.RetryPending {
		t.Fatalf("first failure should schedule one retry after 5m: %+v", failed.Thread)
	}
	latest, err := svc.Store.GetLatestSnapshot(ctx, 12345)
	if err != nil || latest == nil || *latest.Views != 120 {
		t.Fatalf("failure must keep last successful snapshot: %+v, %v", latest, err)
	}

	now = now.Add(5 * time.Minute)
	failedAgain, err := svc.PollThread(ctx, 12345)
	if err == nil {
		t.Fatalf("expected retry error")
	}
	if !failedAgain.Thread.NextPollAt.Equal(now.Add(time.Hour)) || failedAgain.Thread.RetryPending {
		t.Fatalf("second consecutive failure should wait for the normal cycle: %+v", failedAgain.Thread)
	}
	if failedAgain.Thread.ConsecutiveFailures != 2 {
		t.Fatalf("consecutive failures = %d", failedAgain.Thread.ConsecutiveFailures)
	}

	now = now.Add(time.Hour)
	fixture.fail = false
	fixture.views, fixture.replies, fixture.downloads = 200, 20, 25
	recovered, err := svc.PollThread(ctx, 12345)
	if err != nil {
		t.Fatalf("recovery poll: %v", err)
	}
	if recovered.Thread.Status != model.StatusOK || recovered.Thread.ConsecutiveFailures != 0 || recovered.Thread.LastError != "" {
		t.Fatalf("recovered thread = %+v", recovered.Thread)
	}
	if *recovered.Increment.ViewsDelta != 80 || *recovered.Increment.RepliesDelta != 8 || *recovered.Increment.DownloadsDelta != 7 {
		t.Fatalf("recovery increment should compare against last known values: %+v", recovered.Increment)
	}
	if recovered.Thread.Title != "测试帖子" {
		t.Fatalf("title = %q", recovered.Thread.Title)
	}

	history, err := svc.History(ctx, 12345, nil, nil, 0)
	if err != nil || len(history) != 4 {
		t.Fatalf("history count = %d, err=%v", len(history), err)
	}
	periods, err := svc.Increments(ctx, 12345, model.GranularityPoll, nil, nil)
	if err != nil || len(periods) != 4 {
		t.Fatalf("poll increments = %d, err=%v", len(periods), err)
	}
	days, err := svc.Increments(ctx, 12345, model.GranularityDay, nil, nil)
	if err != nil || len(days) == 0 {
		t.Fatalf("day increments = %d, err=%v", len(days), err)
	}
}

func TestServiceExportAndCSV(t *testing.T) {
	ctx := context.Background()
	fixture := &forumFixture{views: 50, replies: 5, downloads: 3}
	svc, cleanup := newTestService(t, fixture)
	defer cleanup()
	now := time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	if _, err := svc.AddThread(ctx, "https://klpbbs.com/forum.php?mod=viewthread&tid=777"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PollThread(ctx, 777); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	fixture.views = 70
	if _, err := svc.PollThread(ctx, 777); err != nil {
		t.Fatal(err)
	}
	exported, err := svc.ExportThread(ctx, 777)
	if err != nil {
		t.Fatal(err)
	}
	if exported.Thread.ID != 777 || len(exported.Snapshots) != 2 || len(exported.Increments) != 2 {
		t.Fatalf("export = %+v", exported)
	}
	csv, err := svc.SnapshotsCSV(ctx, 777)
	if err != nil {
		t.Fatal(err)
	}
	text := string(csv)
	if !strings.Contains(text, "thread_id,title,captured_at") || !strings.Contains(text, "777,测试帖子") {
		t.Fatalf("unexpected csv: %s", text)
	}
	all, err := svc.ExportAll(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("export all = %d, err=%v", len(all), err)
	}
}
