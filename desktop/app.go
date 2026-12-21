package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/energye/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"klpbbs-stats/internal/api"
	"klpbbs-stats/internal/forum"
	"klpbbs-stats/internal/model"
	"klpbbs-stats/internal/service"
	"klpbbs-stats/internal/store"
)

type App struct {
	ctx   context.Context
	store *store.Store
	svc   *service.Service

	initErr   error
	cancel    context.CancelFunc
	schedDone chan struct{}

	apiMu      sync.Mutex
	apiServer  *http.Server
	apiRunning bool

	quitting atomic.Bool
}

type Dashboard struct {
	Views      []model.ThreadView `json:"views"`
	Settings   model.Settings     `json:"settings"`
	APIRunning bool               `json:"api_running"`
	Now        time.Time          `json:"now"`
}

type ThreadDetail struct {
	View       model.ThreadView  `json:"view"`
	History    []model.Snapshot  `json:"history"`
	Increments []model.Increment `json:"increments"`
}

type AddResult struct {
	View    model.ThreadView `json:"view"`
	Warning string           `json:"warning,omitempty"`
}

type PollSummary struct {
	Total     int      `json:"total"`
	Succeeded int      `json:"succeeded"`
	Failed    int      `json:"failed"`
	Errors    []string `json:"errors,omitempty"`
}

type TokenCreated struct {
	Token string      `json:"token"`
	Info  model.Token `json:"info"`
}

func NewApp() *App {
	return &App{}
}

func (a *App) dataDir() string {
	if v := strings.TrimSpace(os.Getenv("KLPBBS_DATA_DIR")); v != "" {
		return v
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "klpbbs-stats-data"
	}
	return filepath.Join(dir, "klpbbs-stats")
}

func (a *App) bg() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	dir := a.dataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.initErr = fmt.Errorf("创建数据目录失败：%w", err)
		return
	}
	st, err := store.Open(filepath.Join(dir, "klpbbs.db"))
	if err != nil {
		a.initErr = err
		return
	}
	a.store = st
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a.svc = service.New(st, forum.NewScraper(forum.DefaultBaseURL, nil))
	a.svc.Logger = logger
	a.svc.OnChange = func() {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "data-updated")
		}
	}
	runCtx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.schedDone = make(chan struct{})
	go func() {
		defer close(a.schedDone)
		_ = a.svc.RunScheduler(runCtx, 5*time.Second)
	}()
	if err := a.applyAPIFromSettings(); err != nil {
		// The error is surfaced by the settings page / dashboard status.
		a.svc.Logger.Error("启动 HTTP API 失败", "error", err)
	}
	if settings, err := st.GetSettings(ctx); err == nil {
		_ = setAutoStart(settings.AutoStart)
	}
}

func (a *App) shutdown(ctx context.Context) {
	if a.cancel != nil {
		a.cancel()
	}
	a.stopAPI()
	if a.schedDone != nil {
		select {
		case <-a.schedDone:
		case <-time.After(5 * time.Second):
		}
	}
	if a.store != nil {
		_ = a.store.Close()
	}
}

func (a *App) ready() error {
	if a.initErr != nil {
		return a.initErr
	}
	if a.svc == nil {
		return fmt.Errorf("服务尚未初始化")
	}
	return nil
}

func (a *App) applyAPIFromSettings() error {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	if a.apiServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = a.apiServer.Shutdown(ctx)
		cancel()
		a.apiServer = nil
		a.apiRunning = false
	}
	settings, err := a.store.GetSettings(a.bg())
	if err != nil {
		return err
	}
	if !settings.APIEnabled {
		return nil
	}
	ln, err := net.Listen("tcp", settings.APIListen)
	if err != nil {
		return fmt.Errorf("启动 HTTP API 失败（%s）：%w", settings.APIListen, err)
	}
	server := &http.Server{
		Handler:           api.NewServer(a.svc),
		ReadHeaderTimeout: 10 * time.Second,
	}
	a.apiServer = server
	a.apiRunning = true
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.svc.Logger.Error("HTTP API 异常退出", "error", err)
			a.apiMu.Lock()
			a.apiRunning = false
			a.apiMu.Unlock()
		}
	}()
	return nil
}

func (a *App) stopAPI() {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	if a.apiServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = a.apiServer.Shutdown(ctx)
		cancel()
		a.apiServer = nil
	}
	a.apiRunning = false
}

func (a *App) apiIsRunning() bool {
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return a.apiRunning
}

func (a *App) GetDashboard() (Dashboard, error) {
	if err := a.ready(); err != nil {
		return Dashboard{}, err
	}
	views, err := a.svc.ThreadsWithLatest(a.bg())
	if err != nil {
		return Dashboard{}, err
	}
	settings, err := a.store.GetSettings(a.bg())
	if err != nil {
		return Dashboard{}, err
	}
	if views == nil {
		views = []model.ThreadView{}
	}
	return Dashboard{Views: views, Settings: settings, APIRunning: a.apiIsRunning(), Now: time.Now().UTC()}, nil
}

func (a *App) GetThreadDetail(tid int64) (ThreadDetail, error) {
	if err := a.ready(); err != nil {
		return ThreadDetail{}, err
	}
	view, err := a.svc.ThreadView(a.bg(), tid)
	if err != nil {
		return ThreadDetail{}, err
	}
	history, err := a.svc.History(a.bg(), tid, nil, nil, 500)
	if err != nil {
		return ThreadDetail{}, err
	}
	raw, err := a.store.GetIncrements(a.bg(), tid, nil, nil)
	if err != nil {
		return ThreadDetail{}, err
	}
	if len(raw) > 500 {
		raw = raw[len(raw)-500:]
	}
	if raw == nil {
		raw = []model.Increment{}
	}
	return ThreadDetail{View: view, History: history, Increments: raw}, nil
}

func (a *App) GetIncrements(tid int64, granularity string) ([]model.PeriodIncrement, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.Increments(a.bg(), tid, granularity, nil, nil)
}

func (a *App) GetHistory(tid int64, limit int) ([]model.Snapshot, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	return a.svc.History(a.bg(), tid, nil, nil, limit)
}

func (a *App) AddThread(rawURL string) (AddResult, error) {
	if err := a.ready(); err != nil {
		return AddResult{}, err
	}
	thread, err := a.svc.AddThread(a.bg(), rawURL)
	if err != nil {
		return AddResult{}, err
	}
	_, pollErr := a.svc.PollThread(a.bg(), thread.ID)
	view, err := a.svc.ThreadView(a.bg(), thread.ID)
	if err != nil {
		return AddResult{}, err
	}
	result := AddResult{View: view}
	if pollErr != nil {
		result.Warning = "帖子已添加，但首次采集失败：" + pollErr.Error()
	}
	return result, nil
}

func (a *App) RemoveThread(tid int64) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.DeleteThread(a.bg(), tid)
}

func (a *App) PollThread(tid int64) (service.PollOutcome, error) {
	if err := a.ready(); err != nil {
		return service.PollOutcome{}, err
	}
	return a.svc.PollThread(a.bg(), tid)
}

func (a *App) PollAll() (PollSummary, error) {
	if err := a.ready(); err != nil {
		return PollSummary{}, err
	}
	threads, err := a.svc.ListThreads(a.bg())
	if err != nil {
		return PollSummary{}, err
	}
	summary := PollSummary{Total: len(threads)}
	for i, thread := range threads {
		if i > 0 {
			time.Sleep(time.Second)
		}
		if _, err := a.svc.PollThread(a.bg(), thread.ID); err != nil {
			summary.Failed++
			summary.Errors = append(summary.Errors, fmt.Sprintf("帖子 %d：%v", thread.ID, err))
		} else {
			summary.Succeeded++
		}
	}
	return summary, nil
}

func (a *App) UpdateThreadInterval(tid int64, seconds int) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.UpdateThreadInterval(a.bg(), tid, seconds)
}

func (a *App) GetSettings() (model.Settings, error) {
	if err := a.ready(); err != nil {
		return model.Settings{}, err
	}
	return a.store.GetSettings(a.bg())
}

func (a *App) SaveSettings(settings model.Settings) (model.Settings, error) {
	if err := a.ready(); err != nil {
		return model.Settings{}, err
	}
	if err := a.store.SaveSettings(a.bg(), settings); err != nil {
		return model.Settings{}, err
	}
	if err := setAutoStart(settings.AutoStart); err != nil {
		return settings, fmt.Errorf("设置已保存，但更新开机自启失败：%w", err)
	}
	if err := a.applyAPIFromSettings(); err != nil {
		return settings, err
	}
	return a.store.GetSettings(a.bg())
}

func (a *App) CreateToken(name string) (TokenCreated, error) {
	if err := a.ready(); err != nil {
		return TokenCreated{}, err
	}
	raw, info, err := a.store.CreateToken(a.bg(), name, time.Now())
	if err != nil {
		return TokenCreated{}, err
	}
	return TokenCreated{Token: raw, Info: info}, nil
}

func (a *App) ListTokens() ([]model.Token, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	tokens, err := a.store.ListTokens(a.bg())
	if tokens == nil {
		tokens = []model.Token{}
	}
	return tokens, err
}

func (a *App) RevokeToken(id int64) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.RevokeToken(a.bg(), id, time.Now())
}

func (a *App) SaveExport(tid int64, format string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	format = strings.ToLower(format)
	var data []byte
	var err error
	var ext, filterName string
	switch format {
	case "json":
		item, e := a.svc.ExportThread(a.bg(), tid)
		if e != nil {
			return "", e
		}
		data, err = json.MarshalIndent(item, "", "  ")
		ext, filterName = "json", "JSON 数据"
	case "csv":
		data, err = a.svc.SnapshotsCSV(a.bg(), tid)
		ext, filterName = "csv", "CSV 表格"
	default:
		return "", fmt.Errorf("导出格式只支持 json 或 csv")
	}
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出帖子数据",
		DefaultFilename: fmt.Sprintf("thread-%d-export.%s", tid, ext),
		Filters:         []runtime.FileFilter{{DisplayName: filterName, Pattern: "*." + ext}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入导出文件失败：%w", err)
	}
	return path, nil
}

func (a *App) SaveAllExport() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	items, err := a.svc.ExportAll(a.bg())
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(map[string]any{"exported_at": time.Now().UTC(), "threads": items}, "", "  ")
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出全部数据",
		DefaultFilename: "klpbbs-stats-export.json",
		Filters:         []runtime.FileFilter{{DisplayName: "JSON 数据", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入导出文件失败：%w", err)
	}
	return path, nil
}

func (a *App) SaveChart(tid int64, chartType, granularity, metric, format, theme string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	data, _, err := a.svc.RenderChart(a.bg(), tid, chartType, granularity, metric, format, theme)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(format)
	if ext != "png" && ext != "svg" {
		return "", fmt.Errorf("图表格式只支持 png 或 svg")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出图表",
		DefaultFilename: fmt.Sprintf("thread-%d-%s.%s", tid, chartType, ext),
		Filters:         []runtime.FileFilter{{DisplayName: strings.ToUpper(ext) + " 图片", Pattern: "*." + ext}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入图表失败：%w", err)
	}
	return path, nil
}

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
}

func (a *App) QuitApp() {
	a.quit()
}

func (a *App) quit() {
	if a.quitting.CompareAndSwap(false, true) {
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
		systray.Quit()
	}
}

func (a *App) trayReady() {
	systray.SetIcon(trayIcon)
	systray.SetTitle("")
	systray.SetTooltip("苦力怕论坛数据统计")
	show := systray.AddMenuItem("显示主窗口", "打开主窗口")
	poll := systray.AddMenuItem("立即采集全部", "依次采集所有已跟踪帖子")
	systray.AddSeparator()
	quit := systray.AddMenuItem("退出", "停止轮询并退出程序")
	show.Click(func() { a.ShowWindow() })
	poll.Click(func() {
		go func() {
			_, _ = a.PollAll()
			a.ShowWindow()
		}()
	})
	quit.Click(func() { a.quit() })
}

func (a *App) trayExit() {
	if !a.quitting.Load() {
		a.quit()
	}
}
