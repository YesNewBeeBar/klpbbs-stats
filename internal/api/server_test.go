package api

import (
	"bytes"
	"context"
	"encoding/json"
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
	"klpbbs-stats/internal/service"
	"klpbbs-stats/internal/store"
)

type apiFixture struct {
	views, replies, downloads int64
}

func (f *apiFixture) page() string {
	return fmt.Sprintf(`<!doctype html><html><head><meta property="og:title" content="API 测试帖" /></head><body>
<span class="f_c y">%d回复&nbsp;&nbsp;&nbsp;%d阅读</span>
<div class="comiis_postlist">
  <div class="comiis_attach"><a href="forum.php?mod=attachment&amp;aid=MjU1NzY5fDg0Y2Q3NTUyfDE3OTc4NDQwOTR8MHwyODAxMw%%3D%%3D&amp;mobile=2">
    <p class="attach_tit"><span class="f_ok">fixture.mcaddon</span></p>
    <p class="attach_size f_c">1.00 MB , 下载次数: %d</p></a></div>
</div></body></html>`, f.replies, f.views, f.downloads)
}

func newAPITest(t *testing.T) (*service.Service, *apiFixture, func()) {
	t.Helper()
	fixture := &apiFixture{views: 100, replies: 10, downloads: 15}
	forumServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, fixture.page())
	}))
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		forumServer.Close()
		t.Fatal(err)
	}
	svc := service.New(st, forum.NewScraper(forumServer.URL, forumServer.Client()))
	svc.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if _, err := svc.AddThread(ctx, "https://klpbbs.com/thread-123-1-1.html"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PollThread(ctx, 123); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	fixture.views, fixture.replies, fixture.downloads = 130, 12, 20
	if _, err := svc.PollThread(ctx, 123); err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_ = st.Close()
		forumServer.Close()
	}
	return svc, fixture, cleanup
}

func doRequest(t *testing.T, handler http.Handler, method, path, token string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAPIAuthPublicModeAndCORS(t *testing.T) {
	svc, _, cleanup := newAPITest(t)
	defer cleanup()
	ctx := context.Background()
	handler := NewServer(svc)

	rec := doRequest(t, handler, http.MethodGet, "/api/v1/threads", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("private mode without token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"unauthorized"`) {
		t.Fatalf("unexpected error body: %s", rec.Body.String())
	}

	rawToken, _, err := svc.Store.CreateToken(ctx, "website", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads", rawToken, map[string]string{"Origin": "https://yesnewbeebar.github.io"})
	if rec.Code != http.StatusOK {
		t.Fatalf("private mode with token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS header = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	var list struct {
		Threads []map[string]any `json:"threads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Threads) != 1 {
		t.Fatalf("threads = %d", len(list.Threads))
	}
	if strings.Contains(rec.Body.String(), "last_error") || strings.Contains(rec.Body.String(), "consecutive_failures") || strings.Contains(rec.Body.String(), "token") {
		t.Fatalf("public response leaked internal fields: %s", rec.Body.String())
	}

	rec = doRequest(t, handler, http.MethodOptions, "/api/v1/threads", "", map[string]string{"Origin": "https://example.org"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "GET") {
		t.Fatalf("preflight methods = %q", rec.Header().Get("Access-Control-Allow-Methods"))
	}

	rec = doRequest(t, handler, http.MethodPost, "/api/v1/threads", rawToken, nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST should be rejected, got %d", rec.Code)
	}

	settings, _ := svc.Store.GetSettings(ctx)
	settings.APIPublicRead = true
	settings.APIRateLimitPerMinute = 0
	if err := svc.Store.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	handler = NewServer(svc)
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public mode without token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "last_error") || strings.Contains(rec.Body.String(), "consecutive_failures") {
		t.Fatalf("public response leaked internal fields: %s", rec.Body.String())
	}

	rec = doRequest(t, handler, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("healthz = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/openapi.json", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"openapi"`) {
		t.Fatalf("openapi = %d", rec.Code)
	}
}

func TestAPIRateLimitAndTokenRevocation(t *testing.T) {
	svc, _, cleanup := newAPITest(t)
	defer cleanup()
	ctx := context.Background()
	settings, _ := svc.Store.GetSettings(ctx)
	settings.APIRateLimitPerMinute = 1
	if err := svc.Store.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	rawToken, info, err := svc.Store.CreateToken(ctx, "limited", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServer(svc)
	first := doRequest(t, handler, http.MethodGet, "/api/v1/threads", rawToken, nil)
	if first.Code != http.StatusOK {
		t.Fatalf("first request = %d %s", first.Code, first.Body.String())
	}
	second := doRequest(t, handler, http.MethodGet, "/api/v1/threads", rawToken, nil)
	if second.Code != http.StatusTooManyRequests || second.Header().Get("Retry-After") == "" {
		t.Fatalf("second request = %d headers=%v body=%s", second.Code, second.Header(), second.Body.String())
	}

	if err := svc.Store.RevokeToken(ctx, info.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	handler = NewServer(svc)
	revoked := doRequest(t, handler, http.MethodGet, "/api/v1/threads", rawToken, nil)
	if revoked.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d %s", revoked.Code, revoked.Body.String())
	}
}

func TestAPIReadEndpointsAndExports(t *testing.T) {
	svc, _, cleanup := newAPITest(t)
	defer cleanup()
	ctx := context.Background()
	settings, _ := svc.Store.GetSettings(ctx)
	settings.APIPublicRead = true
	settings.APIRateLimitPerMinute = 0
	if err := svc.Store.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	handler := NewServer(svc)

	rec := doRequest(t, handler, http.MethodGet, "/api/v1/threads/123", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("thread detail = %d %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Thread struct {
			ID int64 `json:"id"`
		} `json:"thread"`
		LatestSnapshot struct {
			Views int64 `json:"views"`
		} `json:"latest_snapshot"`
		LatestIncrement struct {
			ViewsDelta int64 `json:"views_delta"`
		} `json:"latest_increment"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Thread.ID != 123 || detail.LatestSnapshot.Views != 130 || detail.LatestIncrement.ViewsDelta != 30 {
		t.Fatalf("detail = %+v", detail)
	}

	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/history", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"snapshots"`) {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/increments?granularity=day", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"periods"`) {
		t.Fatalf("increments = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/increments?granularity=hour", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid granularity = %d", rec.Code)
	}

	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/chart?type=line&metric=views&format=png&theme=dark", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("line png = %d type=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/chart?type=bar&metric=views&granularity=day&format=svg", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("bar svg = %d type=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/chart?type=pie&format=svg", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("pie svg = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/chart?type=donut", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid chart type = %d", rec.Code)
	}

	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/export?format=csv", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Body.String(), "thread_id,title,captured_at") {
		t.Fatalf("csv export = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/export?format=json", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"snapshots"`) {
		t.Fatalf("json export = %d", rec.Code)
	}
	rec = doRequest(t, handler, http.MethodGet, "/api/v1/export", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exported_at"`) {
		t.Fatalf("export all = %d", rec.Code)
	}

	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/threads/abc", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid tid = %d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/threads/999", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing thread = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/threads/123/history?from=bad", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad time = %d", rec.Code)
	}
}
