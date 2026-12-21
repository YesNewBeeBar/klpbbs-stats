package api

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"klpbbs-stats/internal/chart"
	"klpbbs-stats/internal/model"
	"klpbbs-stats/internal/service"
	"klpbbs-stats/internal/store"
	"klpbbs-stats/internal/version"
)

//go:embed openapi.json
var openAPISpec []byte

type Server struct {
	svc     *service.Service
	mux     *http.ServeMux
	limiter *rateLimiter
}

func NewServer(svc *service.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux(), limiter: newRateLimiter()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/meta", s.handleMeta)
	s.mux.HandleFunc("GET /api/v1/openapi.json", s.handleOpenAPI)
	s.mux.HandleFunc("GET /api/v1/threads", s.handleThreads)
	s.mux.HandleFunc("GET /api/v1/threads/{tid}", s.handleThread)
	s.mux.HandleFunc("GET /api/v1/threads/{tid}/history", s.handleHistory)
	s.mux.HandleFunc("GET /api/v1/threads/{tid}/increments", s.handleIncrements)
	s.mux.HandleFunc("GET /api/v1/threads/{tid}/chart", s.handleChart)
	s.mux.HandleFunc("GET /api/v1/threads/{tid}/export", s.handleExportThread)
	s.mux.HandleFunc("GET /api/v1/export", s.handleExportAll)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	settings, err := s.svc.Store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "读取服务设置失败")
		return
	}
	s.applyCORS(w, r, settings)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.URL.Path != "/api/v1/openapi.json" && r.URL.Path != "/api/v1/meta" {
		tokenID, ok := s.authorize(w, r, settings)
		if !ok {
			return
		}
		key := "ip:" + clientIP(r)
		if tokenID > 0 {
			key = fmt.Sprintf("token:%d", tokenID)
		}
		if !s.limiter.allow(key, settings.APIRateLimitPerMinute, time.Now()) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request, settings model.Settings) (int64, bool) {
	if settings.APIPublicRead {
		return 0, true
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
		w.Header().Set("WWW-Authenticate", `Bearer realm="klpbbs-stats"`)
		writeError(w, http.StatusUnauthorized, "unauthorized", "该接口需要只读 Bearer Key")
		return 0, false
	}
	raw := strings.TrimSpace(header[len("Bearer "):])
	token, ok, err := s.svc.Store.ValidateToken(r.Context(), raw, time.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "校验访问 Key 失败")
		return 0, false
	}
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="klpbbs-stats"`)
		writeError(w, http.StatusUnauthorized, "invalid_token", "访问 Key 无效或已吊销")
		return 0, false
	}
	return token.ID, true
}

func (s *Server) applyCORS(w http.ResponseWriter, r *http.Request, settings model.Settings) {
	origin := r.Header.Get("Origin")
	allowed := strings.TrimSpace(settings.APIAllowOrigins)
	if allowed == "" || allowed == "*" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else if origin != "" {
		for _, candidate := range strings.Split(allowed, ",") {
			if strings.TrimSpace(candidate) == origin {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
				break
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After, Content-Disposition")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	settings, err := s.svc.Store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "读取服务设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":                  "klpbbs-stats",
		"version":               version.Version,
		"timezone":              settings.Timezone,
		"public_read_only":      settings.APIPublicRead,
		"rate_limit_per_minute": settings.APIRateLimitPerMinute,
		"granularities":         []string{model.GranularityPoll, model.GranularityDay, model.GranularityWeek, model.GranularityMonth},
	})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

func (s *Server) handleThreads(w http.ResponseWriter, r *http.Request) {
	views, err := s.svc.ThreadsWithLatest(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	out := make([]publicThreadView, 0, len(views))
	for _, v := range views {
		out = append(out, publicView(v))
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": out})
}

func (s *Server) handleThread(w http.ResponseWriter, r *http.Request) {
	tid, ok := parseTID(w, r)
	if !ok {
		return
	}
	view, err := s.svc.ThreadView(r.Context(), tid)
	if err != nil {
		s.handleServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, publicView(view))
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	tid, ok := parseTID(w, r)
	if !ok {
		return
	}
	from, to, ok := s.parseTimeRange(w, r)
	if !ok {
		return
	}
	limit := 1000
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 5000 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit 必须是 1 到 5000 之间的整数")
			return
		}
		limit = n
	}
	snapshots, err := s.svc.History(r.Context(), tid, from, to, limit)
	if err != nil {
		s.handleServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread_id": tid, "snapshots": snapshots})
}

func (s *Server) handleIncrements(w http.ResponseWriter, r *http.Request) {
	tid, ok := parseTID(w, r)
	if !ok {
		return
	}
	from, to, ok := s.parseTimeRange(w, r)
	if !ok {
		return
	}
	granularity := r.URL.Query().Get("granularity")
	if granularity == "" {
		granularity = model.GranularityDay
	}
	periods, err := s.svc.Increments(r.Context(), tid, granularity, from, to)
	if err != nil {
		if strings.Contains(err.Error(), "不支持的聚合粒度") {
			writeError(w, http.StatusBadRequest, "invalid_granularity", "granularity 只支持 poll、day、week、month")
			return
		}
		s.handleServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread_id": tid, "granularity": granularity, "periods": periods})
}

func (s *Server) handleChart(w http.ResponseWriter, r *http.Request) {
	tid, ok := parseTID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	data, contentType, err := s.svc.RenderChart(r.Context(), tid, q.Get("type"), q.Get("granularity"), q.Get("metric"), q.Get("format"), q.Get("theme"))
	if err != nil {
		if errors.Is(err, chart.ErrNoData) {
			writeError(w, http.StatusNotFound, "no_data", "暂无可绘制的数据")
			return
		}
		if strings.Contains(err.Error(), "图表类型只支持") || strings.Contains(err.Error(), "不支持的指标") || strings.Contains(err.Error(), "不支持的聚合粒度") || strings.Contains(err.Error(), "图表格式只支持") {
			writeError(w, http.StatusBadRequest, "invalid_chart_request", err.Error())
			return
		}
		s.handleServiceError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleExportThread(w http.ResponseWriter, r *http.Request) {
	tid, ok := parseTID(w, r)
	if !ok {
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" || format == "json" {
		data, err := s.svc.ExportThread(r.Context(), tid)
		if err != nil {
			s.handleServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, data)
		return
	}
	if format == "csv" {
		data, err := s.svc.SnapshotsCSV(r.Context(), tid)
		if err != nil {
			s.handleServiceError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="thread-%d-snapshots.csv"`, tid))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_format", "format 只支持 json 或 csv")
}

func (s *Server) handleExportAll(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.ExportAll(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exported_at": time.Now().UTC(), "threads": data})
}

func parseTID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	tid, err := strconv.ParseInt(r.PathValue("tid"), 10, 64)
	if err != nil || tid <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_thread_id", "帖子 ID 无效")
		return 0, false
	}
	return tid, true
}

func (s *Server) parseTimeRange(w http.ResponseWriter, r *http.Request) (*time.Time, *time.Time, bool) {
	loc, err := s.svc.Location(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "读取时区设置失败")
		return nil, nil, false
	}
	parse := func(raw string, endOfDay bool) (*time.Time, error) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil, nil
		}
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			u := t.UTC()
			return &u, nil
		}
		if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			if endOfDay {
				t = t.AddDate(0, 0, 1)
			}
			u := t.UTC()
			return &u, nil
		}
		return nil, fmt.Errorf("时间格式无效，请使用 RFC3339 或 YYYY-MM-DD")
	}
	from, err := parse(r.URL.Query().Get("from"), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_time", "from "+err.Error())
		return nil, nil, false
	}
	to, err := parse(r.URL.Query().Get("to"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_time", "to "+err.Error())
		return nil, nil, false
	}
	if from != nil && to != nil && !from.Before(*to) {
		writeError(w, http.StatusBadRequest, "invalid_time_range", "from 必须早于 to")
		return nil, nil, false
	}
	return from, to, true
}

func (s *Server) handleServiceError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "帖子不存在")
		return
	}
	s.internalError(w, r, err)
}

func (s *Server) internalError(w http.ResponseWriter, r *http.Request, err error) {
	if s.svc.Logger != nil {
		s.svc.Logger.Error("API 内部错误", "path", r.URL.Path, "error", err)
	}
	writeError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误")
}

type publicThread struct {
	ID              int64      `json:"id"`
	URL             string     `json:"url"`
	Title           string     `json:"title"`
	IntervalSeconds int        `json:"interval_seconds"`
	Status          string     `json:"status"`
	LastAttemptAt   *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt   *time.Time `json:"last_success_at,omitempty"`
	NextPollAt      time.Time  `json:"next_poll_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

type publicThreadView struct {
	Thread          publicThread     `json:"thread"`
	LatestSnapshot  *model.Snapshot  `json:"latest_snapshot"`
	LatestIncrement *model.Increment `json:"latest_increment"`
}

func publicView(v model.ThreadView) publicThreadView {
	return publicThreadView{
		Thread: publicThread{
			ID:              v.Thread.ID,
			URL:             v.Thread.URL,
			Title:           v.Thread.Title,
			IntervalSeconds: v.Thread.IntervalSeconds,
			Status:          v.Thread.Status,
			LastAttemptAt:   v.Thread.LastAttemptAt,
			LastSuccessAt:   v.Thread.LastSuccessAt,
			NextPollAt:      v.Thread.NextPollAt,
			CreatedAt:       v.Thread.CreatedAt,
		},
		LatestSnapshot:  v.LatestSnapshot,
		LatestIncrement: v.LatestIncrement,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
			if parsed := net.ParseIP(first); parsed != nil {
				return parsed.String()
			}
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			if parsed := net.ParseIP(realIP); parsed != nil {
				return parsed.String()
			}
		}
	}
	if ip != nil {
		return ip.String()
	}
	return host
}

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: map[string]*tokenBucket{}}
}

func (l *rateLimiter) allow(key string, perMinute int, now time.Time) bool {
	if perMinute <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 2048 {
		for k, b := range l.buckets {
			if now.Sub(b.last) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	b := l.buckets[key]
	capacity := float64(perMinute)
	if b == nil {
		b = &tokenBucket{tokens: capacity, last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(capacity, b.tokens+elapsed*capacity/60)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
