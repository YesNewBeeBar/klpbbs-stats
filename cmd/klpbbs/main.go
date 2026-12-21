package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	_ "time/tzdata"

	"klpbbs-stats/internal/api"
	"klpbbs-stats/internal/chart"
	"klpbbs-stats/internal/forum"
	"klpbbs-stats/internal/model"
	"klpbbs-stats/internal/service"
	"klpbbs-stats/internal/store"
	"klpbbs-stats/internal/version"
)

type app struct {
	jsonMode bool
	dataDir  string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	global := flag.NewFlagSet("klpbbs", flag.ContinueOnError)
	global.SetOutput(stderr)
	jsonMode := global.Bool("json", false, "以 JSON 输出，便于程序或 AI 读取")
	dataDir := global.String("data-dir", defaultDataDir(), "数据目录（也可用 KLPBBS_DATA_DIR）")
	showVersion := global.Bool("version", false, "显示版本")
	global.Usage = func() { printHelp(stderr) }
	if err := global.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, version.Version)
		return 0
	}
	rest := global.Args()
	if len(rest) == 0 {
		printHelp(stderr)
		return 2
	}
	a := &app{jsonMode: *jsonMode, dataDir: *dataDir}
	cmd, cmdArgs := rest[0], rest[1:]
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		printHelp(stdout)
		return 0
	}
	ctx := context.Background()
	switch cmd {
	case "version":
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, map[string]string{"version": version.Version})
		}
		fmt.Fprintln(stdout, version.Version)
		return 0
	case "add":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdAdd(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "remove", "rm":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdRemove(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "list", "ls":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdList(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "show":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdShow(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "poll":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdPoll(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "history":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdHistory(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "increments":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdIncrements(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "chart":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdChart(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "export":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdExport(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "serve":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdServe(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "settings":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdSettings(ctx, svc, cmdArgs, stdout, stderr)
		})
	case "token":
		return a.withService(ctx, stderr, func(svc *service.Service) int {
			return a.cmdToken(ctx, svc, cmdArgs, stdout, stderr)
		})
	default:
		fmt.Fprintf(stderr, "未知命令：%s\n\n", cmd)
		printHelp(stderr)
		return 2
	}
}

func defaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv("KLPBBS_DATA_DIR")); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if dir, err := os.UserConfigDir(); err == nil {
			return filepath.Join(dir, "klpbbs-stats")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "share", "klpbbs-stats")
	}
	return "klpbbs-stats-data"
}

func (a *app) withService(ctx context.Context, stderr io.Writer, fn func(*service.Service) int) int {
	st, err := store.Open(filepath.Join(a.dataDir, "klpbbs.db"))
	if err != nil {
		return a.fail(stderr, 1, "open_data", err)
	}
	defer st.Close()
	svc := service.New(st, forum.NewScraper(forum.DefaultBaseURL, nil))
	return fn(svc)
}

func (a *app) fail(stderr io.Writer, code int, errCode string, err error) int {
	if a.jsonMode {
		b, _ := json.MarshalIndent(map[string]any{"error": map[string]string{"code": errCode, "message": err.Error()}}, "", "  ")
		fmt.Fprintln(stderr, string(b))
	} else {
		fmt.Fprintln(stderr, "错误："+err.Error())
	}
	return code
}

func (a *app) writeJSON(stdout, stderr io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return a.fail(stderr, 1, "encode_error", err)
	}
	fmt.Fprintln(stdout, string(b))
	return 0
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `klpbbs-stats - 苦力怕论坛帖子数据采集与只读 API

用法：klpbbs [--data-dir 目录] [--json] <命令> [参数]

命令：
  add [--no-poll] <链接>...       添加帖子，默认立即首次采集
  remove <帖子ID>                 删除帖子及其全部历史
  list                            列出跟踪的帖子与最新数据
  show <帖子ID>                   查看最新值、附件与最近增量
  poll [--all] [帖子ID...]        立即采集指定帖子；--all 采集全部；否则只采集到期的
  history <帖子ID> [--from --to --limit]       查看历史快照
  increments <帖子ID> [--granularity day]      查看新增量（poll/day/week/month）
  chart <帖子ID> [--type line] [--metric views] [--granularity day] [--format svg] [--theme light] [--out 文件]
  export [帖子ID] [--format json|csv] [--out 文件]
  serve [--listen 地址] [--public-read] [--rate-limit 次数] [--allow-origins 来源] [--tick 5s]
  settings get | settings set <键> <值>
  token create <名称> | token list | token revoke <ID>
  version

设置键：interval, timezone, api_listen, public_read, allow_origins, rate_limit, api_enabled, auto_start
示例：
  klpbbs --data-dir /var/lib/klpbbs-stats add https://klpbbs.com/thread-12345-1-1.html
  klpbbs --json list
  klpbbs serve --listen 127.0.0.1:8787 --public-read
`)
}

func (a *app) cmdAdd(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noPoll := fs.Bool("no-poll", false, "只添加，不立即采集")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("请至少提供一个帖子链接"))
	}
	type addResult struct {
		Input   string               `json:"input"`
		Outcome *service.PollOutcome `json:"outcome,omitempty"`
		Thread  *model.Thread        `json:"thread,omitempty"`
		Error   string               `json:"error,omitempty"`
	}
	results := make([]addResult, 0, fs.NArg())
	exitCode := 0
	for i, raw := range fs.Args() {
		if i > 0 && !*noPoll {
			time.Sleep(time.Second)
		}
		result := addResult{Input: raw}
		thread, err := svc.AddThread(ctx, raw)
		if err != nil {
			result.Error = err.Error()
			exitCode = 1
			results = append(results, result)
			continue
		}
		if *noPoll {
			result.Thread = &thread
		} else {
			outcome, pollErr := svc.PollThread(ctx, thread.ID)
			result.Outcome = &outcome
			if pollErr != nil {
				result.Error = pollErr.Error()
				exitCode = 1
			}
		}
		results = append(results, result)
	}
	if a.jsonMode {
		var out any = results
		if len(results) == 1 {
			out = results[0]
		}
		if code := a.writeJSON(stdout, stderr, out); code != 0 {
			return code
		}
		return exitCode
	}
	for _, r := range results {
		if r.Error != "" {
			fmt.Fprintf(stderr, "%s：%s\n", r.Input, r.Error)
			continue
		}
		if r.Outcome != nil {
			fmt.Fprintf(stdout, "已添加并采集：帖子 %d，状态 %s", r.Outcome.Thread.ID, r.Outcome.Thread.Status)
			if r.Outcome.Snapshot != nil {
				fmt.Fprintf(stdout, "，浏览 %s，回复 %s，附件下载 %s", fmtCount(r.Outcome.Snapshot.Views), fmtCount(r.Outcome.Snapshot.Replies), fmtCount(r.Outcome.Snapshot.DownloadsTotal))
			}
			fmt.Fprintln(stdout)
		} else if r.Thread != nil {
			fmt.Fprintf(stdout, "已添加：帖子 %d（尚未采集）\n", r.Thread.ID)
		}
	}
	return exitCode
}

func (a *app) cmdRemove(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：remove <帖子ID>"))
	}
	tid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || tid <= 0 {
		return a.fail(stderr, 2, "invalid_thread_id", fmt.Errorf("帖子 ID 无效"))
	}
	if err := svc.DeleteThread(ctx, tid); err != nil {
		return a.fail(stderr, 1, "delete_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"deleted": tid})
	}
	fmt.Fprintf(stdout, "已删除帖子 %d 及其全部历史\n", tid)
	return 0
}

func (a *app) cmdList(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	views, err := svc.ThreadsWithLatest(ctx)
	if err != nil {
		return a.fail(stderr, 1, "list_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"threads": views})
	}
	if len(views) == 0 {
		fmt.Fprintln(stdout, "还没有跟踪任何帖子。使用 add <链接> 添加。")
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "帖子ID\t标题\t状态\t浏览\t回复\t附件下载\t最近成功")
	for _, v := range views {
		title := v.Thread.Title
		if title == "" {
			title = "(尚未采集标题)"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", v.Thread.ID, truncateDisplay(title, 30), statusLabel(v.Thread.Status), viewMetric(v.LatestSnapshot, "views"), viewMetric(v.LatestSnapshot, "replies"), viewMetric(v.LatestSnapshot, "downloads"), formatTimePtr(v.Thread.LastSuccessAt))
	}
	_ = tw.Flush()
	return 0
}

func (a *app) cmdShow(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：show <帖子ID>"))
	}
	tid, err := parseTID(args[0])
	if err != nil {
		return a.fail(stderr, 2, "invalid_thread_id", err)
	}
	view, err := svc.ThreadView(ctx, tid)
	if err != nil {
		return a.fail(stderr, 1, "show_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, view)
	}
	fmt.Fprintf(stdout, "帖子 %d：%s\n", view.Thread.ID, view.Thread.Title)
	fmt.Fprintf(stdout, "链接：%s\n状态：%s\n轮询间隔：%d 秒\n", view.Thread.URL, statusLabel(view.Thread.Status), view.Thread.IntervalSeconds)
	fmt.Fprintf(stdout, "最近尝试：%s\n最近成功：%s\n下次采集：%s\n", formatTimePtr(view.Thread.LastAttemptAt), formatTimePtr(view.Thread.LastSuccessAt), view.Thread.NextPollAt.In(time.Local).Format("2006-01-02 15:04:05"))
	if view.Thread.LastError != "" {
		fmt.Fprintf(stdout, "最近错误：%s\n", view.Thread.LastError)
	}
	if view.LatestSnapshot != nil {
		s := view.LatestSnapshot
		fmt.Fprintf(stdout, "\n最新快照（%s，%s）：\n", s.CapturedAt.In(time.Local).Format("2006-01-02 15:04:05"), s.Status)
		fmt.Fprintf(stdout, "  浏览量：%s\n  评论量：%s\n  附件下载合计：%s\n", fmtCount(s.Views), fmtCount(s.Replies), fmtCount(s.DownloadsTotal))
		if len(s.Attachments) > 0 {
			fmt.Fprintln(stdout, "  附件：")
			for _, att := range s.Attachments {
				fmt.Fprintf(stdout, "    [%d] %s  %s  下载 %s\n", att.AID, att.Filename, att.SizeText, fmtCount(att.Downloads))
			}
		}
		if len(s.Warnings) > 0 {
			fmt.Fprintf(stdout, "  提示：%s\n", strings.Join(s.Warnings, "；"))
		}
	}
	if inc := view.LatestIncrement; inc != nil {
		fmt.Fprintf(stdout, "\n最近一次新增（%s）：浏览 %s，回复 %s，附件下载 %s\n", inc.CapturedAt.In(time.Local).Format("2006-01-02 15:04:05"), fmtDeltaCLI(inc.ViewsDelta), fmtDeltaCLI(inc.RepliesDelta), fmtDeltaCLI(inc.DownloadsDelta))
	}
	return 0
}

func (a *app) cmdPoll(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("poll", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "采集所有已跟踪帖子（不只是到期的）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var outcomes []service.PollOutcome
	var errs []string
	if *all {
		threads, err := svc.ListThreads(ctx)
		if err != nil {
			return a.fail(stderr, 1, "list_failed", err)
		}
		for i, t := range threads {
			if i > 0 {
				time.Sleep(time.Second)
			}
			outcome, err := svc.PollThread(ctx, t.ID)
			outcomes = append(outcomes, outcome)
			if err != nil {
				errs = append(errs, fmt.Sprintf("帖子 %d：%v", t.ID, err))
			}
		}
	} else if fs.NArg() == 0 {
		out, err := svc.PollDue(ctx)
		outcomes = out
		if err != nil {
			errs = append(errs, err.Error())
		}
	} else {
		for i, raw := range fs.Args() {
			tid, err := parseTID(raw)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s：%v", raw, err))
				continue
			}
			if i > 0 {
				time.Sleep(time.Second)
			}
			outcome, err := svc.PollThread(ctx, tid)
			outcomes = append(outcomes, outcome)
			if err != nil {
				errs = append(errs, fmt.Sprintf("帖子 %d：%v", tid, err))
			}
		}
	}
	if a.jsonMode {
		payload := map[string]any{"outcomes": outcomes}
		if len(errs) > 0 {
			payload["errors"] = errs
		}
		code := a.writeJSON(stdout, stderr, payload)
		if code != 0 {
			return code
		}
		if len(errs) > 0 {
			return 1
		}
		return 0
	}
	for _, o := range outcomes {
		if o.Thread.Status == model.StatusError {
			fmt.Fprintf(stdout, "帖子 %d 采集失败：%s（下次 %s）\n", o.Thread.ID, o.Thread.LastError, o.Thread.NextPollAt.In(time.Local).Format("15:04:05"))
			continue
		}
		fmt.Fprintf(stdout, "帖子 %d 采集完成：状态 %s，浏览 %s，回复 %s，附件下载 %s", o.Thread.ID, o.Thread.Status, viewMetric(o.Snapshot, "views"), viewMetric(o.Snapshot, "replies"), viewMetric(o.Snapshot, "downloads"))
		if o.Increment != nil {
			fmt.Fprintf(stdout, "；本次新增 浏览 %s / 回复 %s / 下载 %s", fmtDeltaCLI(o.Increment.ViewsDelta), fmtDeltaCLI(o.Increment.RepliesDelta), fmtDeltaCLI(o.Increment.DownloadsDelta))
		}
		fmt.Fprintln(stdout)
	}
	for _, e := range errs {
		fmt.Fprintln(stderr, "错误："+e)
	}
	if len(errs) > 0 {
		return 1
	}
	return 0
}

func (a *app) cmdHistory(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：history <帖子ID> [--from --to --limit]"))
	}
	tid, err := parseTID(args[0])
	if err != nil {
		return a.fail(stderr, 2, "invalid_thread_id", err)
	}
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fromRaw := fs.String("from", "", "起始时间")
	toRaw := fs.String("to", "", "结束时间")
	limit := fs.Int("limit", 1000, "最多返回最近 N 条")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	from, to, err := parseTimeRangeCLI(svc, ctx, *fromRaw, *toRaw)
	if err != nil {
		return a.fail(stderr, 2, "invalid_time", err)
	}
	snapshots, err := svc.History(ctx, tid, from, to, *limit)
	if err != nil {
		return a.fail(stderr, 1, "history_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"thread_id": tid, "snapshots": snapshots})
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "采集时间\t状态\t浏览\t回复\t附件下载\t附件数")
	for _, s := range snapshots {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\n", s.CapturedAt.In(time.Local).Format("2006-01-02 15:04:05"), s.Status, fmtCount(s.Views), fmtCount(s.Replies), fmtCount(s.DownloadsTotal), len(s.Attachments))
	}
	_ = tw.Flush()
	return 0
}

func (a *app) cmdIncrements(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：increments <帖子ID> [--granularity day] [--from --to]"))
	}
	tid, err := parseTID(args[0])
	if err != nil {
		return a.fail(stderr, 2, "invalid_thread_id", err)
	}
	fs := flag.NewFlagSet("increments", flag.ContinueOnError)
	fs.SetOutput(stderr)
	granularity := fs.String("granularity", model.GranularityDay, "poll/day/week/month")
	fromRaw := fs.String("from", "", "起始时间")
	toRaw := fs.String("to", "", "结束时间")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	from, to, err := parseTimeRangeCLI(svc, ctx, *fromRaw, *toRaw)
	if err != nil {
		return a.fail(stderr, 2, "invalid_time", err)
	}
	periods, err := svc.Increments(ctx, tid, *granularity, from, to)
	if err != nil {
		return a.fail(stderr, 1, "increments_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"thread_id": tid, "granularity": *granularity, "periods": periods})
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "周期\t进行中\t抓取次数\t浏览新增\t回复新增\t下载新增")
	for _, p := range periods {
		fmt.Fprintf(tw, "%s\t%t\t%d\t%s\t%s\t%s\n", p.Label, p.InProgress, p.PollCount, fmtDeltaCLI(p.ViewsDelta), fmtDeltaCLI(p.RepliesDelta), fmtDeltaCLI(p.DownloadsDelta))
	}
	_ = tw.Flush()
	return 0
}

func (a *app) cmdChart(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：chart <帖子ID> [--type line] [--metric views] [--granularity day] [--format svg] [--theme light] [--out 文件]"))
	}
	tid, err := parseTID(args[0])
	if err != nil {
		return a.fail(stderr, 2, "invalid_thread_id", err)
	}
	fs := flag.NewFlagSet("chart", flag.ContinueOnError)
	fs.SetOutput(stderr)
	chartType := fs.String("type", "line", "line/bar/pie")
	metric := fs.String("metric", "views", "views/replies/downloads")
	granularity := fs.String("granularity", model.GranularityDay, "poll/day/week/month（仅 bar）")
	format := fs.String("format", "svg", "svg/png")
	theme := fs.String("theme", "light", "light/dark")
	out := fs.String("out", "", "输出文件；- 表示写到标准输出")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	data, contentType, err := svc.RenderChart(ctx, tid, *chartType, *granularity, *metric, *format, *theme)
	if err != nil {
		if errors.Is(err, chart.ErrNoData) {
			return a.fail(stderr, 1, "no_data", err)
		}
		return a.fail(stderr, 1, "chart_failed", err)
	}
	if *out == "-" {
		if _, err := stdout.Write(data); err != nil {
			return a.fail(stderr, 1, "write_failed", err)
		}
		return 0
	}
	path := *out
	if path == "" {
		path = fmt.Sprintf("thread-%d-%s.%s", tid, *chartType, *format)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return a.fail(stderr, 1, "write_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"path": path, "bytes": len(data), "content_type": contentType})
	}
	fmt.Fprintf(stdout, "已生成图表：%s（%d 字节）\n", path, len(data))
	return 0
}

func (a *app) cmdExport(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "json", "json/csv")
	out := fs.String("out", "", "输出文件；留空写到标准输出")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：export [帖子ID] [--format json|csv] [--out 文件]"))
	}
	var data []byte
	var err error
	contentType := "application/json; charset=utf-8"
	if fs.NArg() == 1 {
		tid, parseErr := parseTID(fs.Arg(0))
		if parseErr != nil {
			return a.fail(stderr, 2, "invalid_thread_id", parseErr)
		}
		switch strings.ToLower(*format) {
		case "json":
			item, e := svc.ExportThread(ctx, tid)
			err = e
			if err == nil {
				data, err = json.MarshalIndent(item, "", "  ")
			}
		case "csv":
			data, err = svc.SnapshotsCSV(ctx, tid)
			contentType = "text/csv; charset=utf-8"
		default:
			return a.fail(stderr, 2, "invalid_format", fmt.Errorf("format 只支持 json 或 csv"))
		}
	} else {
		if strings.ToLower(*format) != "json" {
			return a.fail(stderr, 2, "invalid_format", fmt.Errorf("导出全部帖子时只支持 json；CSV 请指定单个帖子 ID"))
		}
		items, e := svc.ExportAll(ctx)
		err = e
		if err == nil {
			data, err = json.MarshalIndent(map[string]any{"exported_at": time.Now().UTC(), "threads": items}, "", "  ")
		}
	}
	if err != nil {
		return a.fail(stderr, 1, "export_failed", err)
	}
	if *out == "" || *out == "-" {
		if _, err := stdout.Write(data); err != nil {
			return a.fail(stderr, 1, "write_failed", err)
		}
		if len(data) > 0 && data[len(data)-1] != '\n' {
			fmt.Fprintln(stdout)
		}
		return 0
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return a.fail(stderr, 1, "write_failed", err)
	}
	if a.jsonMode {
		return a.writeJSON(stdout, stderr, map[string]any{"path": *out, "bytes": len(data), "content_type": contentType})
	}
	fmt.Fprintf(stdout, "已导出：%s（%d 字节）\n", *out, len(data))
	return 0
}

func (a *app) cmdServe(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "", "API 监听地址，例如 127.0.0.1:8787")
	publicRead := fs.Bool("public-read", false, "开启公开只读 API（无需 Key）")
	rateLimit := fs.Int("rate-limit", -1, "每 IP 每分钟请求上限；0 关闭限流")
	allowOrigins := fs.String("allow-origins", "", "允许的 CORS 来源，逗号分隔，* 表示任意")
	tick := fs.Duration("tick", 5*time.Second, "调度器检查到期任务的间隔")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	settings, err := svc.Store.GetSettings(ctx)
	if err != nil {
		return a.fail(stderr, 1, "settings_failed", err)
	}
	changed := false
	if *listen != "" {
		settings.APIListen = *listen
		changed = true
	}
	if *publicRead {
		settings.APIPublicRead = true
		changed = true
	}
	if *rateLimit >= 0 {
		settings.APIRateLimitPerMinute = *rateLimit
		changed = true
	}
	if *allowOrigins != "" {
		settings.APIAllowOrigins = *allowOrigins
		changed = true
	}
	if changed {
		if err := svc.Store.SaveSettings(ctx, settings); err != nil {
			return a.fail(stderr, 1, "settings_failed", err)
		}
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	svc.Logger = logger
	handler := api.NewServer(svc)
	server := &http.Server{Addr: settings.APIListen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	runCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		_ = svc.RunScheduler(runCtx, *tick)
	}()
	errCh := make(chan error, 1)
	go func() {
		logger.Info("HTTP API 已启动", "listen", settings.APIListen, "public_read_only", settings.APIPublicRead, "rate_limit_per_minute", settings.APIRateLimitPerMinute)
		errCh <- server.ListenAndServe()
	}()
	select {
	case <-runCtx.Done():
		logger.Info("正在停止服务")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			stop()
			<-schedDone
			return a.fail(stderr, 1, "serve_failed", err)
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	<-schedDone
	return 0
}

func (a *app) cmdSettings(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：settings get | settings set <键> <值>"))
	}
	switch args[0] {
	case "get":
		settings, err := svc.Store.GetSettings(ctx)
		if err != nil {
			return a.fail(stderr, 1, "settings_failed", err)
		}
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, settings)
		}
		fmt.Fprintf(stdout, "interval=%d\ntimezone=%s\napi_listen=%s\npublic_read=%t\nallow_origins=%s\nrate_limit=%d\napi_enabled=%t\nauto_start=%t\n", settings.DefaultIntervalSeconds, settings.Timezone, settings.APIListen, settings.APIPublicRead, settings.APIAllowOrigins, settings.APIRateLimitPerMinute, settings.APIEnabled, settings.AutoStart)
		return 0
	case "set":
		if len(args) != 3 {
			return a.fail(stderr, 2, "usage", fmt.Errorf("用法：settings set <键> <值>"))
		}
		settings, err := svc.Store.GetSettings(ctx)
		if err != nil {
			return a.fail(stderr, 1, "settings_failed", err)
		}
		key, value := args[1], args[2]
		switch key {
		case "interval":
			n, err := strconv.Atoi(value)
			if err != nil {
				return a.fail(stderr, 2, "invalid_value", fmt.Errorf("interval 必须是整数秒"))
			}
			settings.DefaultIntervalSeconds = n
		case "timezone":
			settings.Timezone = value
		case "api_listen":
			settings.APIListen = value
		case "public_read":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return a.fail(stderr, 2, "invalid_value", fmt.Errorf("public_read 必须是 true 或 false"))
			}
			settings.APIPublicRead = b
		case "allow_origins":
			settings.APIAllowOrigins = value
		case "rate_limit":
			n, err := strconv.Atoi(value)
			if err != nil {
				return a.fail(stderr, 2, "invalid_value", fmt.Errorf("rate_limit 必须是整数"))
			}
			settings.APIRateLimitPerMinute = n
		case "api_enabled":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return a.fail(stderr, 2, "invalid_value", fmt.Errorf("api_enabled 必须是 true 或 false"))
			}
			settings.APIEnabled = b
		case "auto_start":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return a.fail(stderr, 2, "invalid_value", fmt.Errorf("auto_start 必须是 true 或 false"))
			}
			settings.AutoStart = b
		default:
			return a.fail(stderr, 2, "unknown_setting", fmt.Errorf("未知设置键：%s", key))
		}
		if err := svc.Store.SaveSettings(ctx, settings); err != nil {
			return a.fail(stderr, 1, "settings_failed", err)
		}
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, settings)
		}
		fmt.Fprintf(stdout, "已更新 %s=%s\n", key, value)
		return 0
	default:
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：settings get | settings set <键> <值>"))
	}
}

func (a *app) cmdToken(ctx context.Context, svc *service.Service, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：token create <名称> | token list | token revoke <ID>"))
	}
	switch args[0] {
	case "create":
		if len(args) != 2 {
			return a.fail(stderr, 2, "usage", fmt.Errorf("用法：token create <名称>"))
		}
		raw, info, err := svc.Store.CreateToken(ctx, args[1], time.Now())
		if err != nil {
			return a.fail(stderr, 1, "token_failed", err)
		}
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, map[string]any{"token": raw, "info": info})
		}
		fmt.Fprintf(stdout, "已创建只读 Key（只显示这一次，请妥善保存）：\n%s\n", raw)
		fmt.Fprintf(stdout, "ID=%d 名称=%s 前缀=%s\n", info.ID, info.Name, info.Prefix)
		return 0
	case "list":
		tokens, err := svc.Store.ListTokens(ctx)
		if err != nil {
			return a.fail(stderr, 1, "token_failed", err)
		}
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, map[string]any{"tokens": tokens})
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\t名称\t前缀\t创建时间\t最近使用\t已吊销")
		for _, t := range tokens {
			revoked := "否"
			if t.RevokedAt != nil {
				revoked = "是"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Prefix, t.CreatedAt.In(time.Local).Format("2006-01-02 15:04"), formatTimePtr(t.LastUsedAt), revoked)
		}
		_ = tw.Flush()
		return 0
	case "revoke":
		if len(args) != 2 {
			return a.fail(stderr, 2, "usage", fmt.Errorf("用法：token revoke <ID>"))
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || id <= 0 {
			return a.fail(stderr, 2, "invalid_token_id", fmt.Errorf("Key ID 无效"))
		}
		if err := svc.Store.RevokeToken(ctx, id, time.Now()); err != nil {
			return a.fail(stderr, 1, "token_failed", err)
		}
		if a.jsonMode {
			return a.writeJSON(stdout, stderr, map[string]any{"revoked": id})
		}
		fmt.Fprintf(stdout, "已吊销 Key ID %d\n", id)
		return 0
	default:
		return a.fail(stderr, 2, "usage", fmt.Errorf("用法：token create <名称> | token list | token revoke <ID>"))
	}
}

func parseTID(raw string) (int64, error) {
	tid, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || tid <= 0 {
		return 0, fmt.Errorf("帖子 ID 无效")
	}
	return tid, nil
}

func parseTimeRangeCLI(svc *service.Service, ctx context.Context, fromRaw, toRaw string) (*time.Time, *time.Time, error) {
	loc, err := svc.Location(ctx)
	if err != nil {
		return nil, nil, err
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
		return nil, fmt.Errorf("时间格式无效：%s", raw)
	}
	from, err := parse(fromRaw, false)
	if err != nil {
		return nil, nil, err
	}
	to, err := parse(toRaw, true)
	if err != nil {
		return nil, nil, err
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, nil, fmt.Errorf("from 必须早于 to")
	}
	return from, to, nil
}

func fmtCount(v *int64) string {
	if v == nil {
		return "缺失"
	}
	return commaInt(*v)
}

func fmtDeltaCLI(v *int64) string {
	if v == nil {
		return "缺失"
	}
	return commaInt(*v)
}

func commaInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ",")
	if neg {
		out = "-" + out
	}
	return out
}

func statusLabel(status string) string {
	switch status {
	case model.StatusOK:
		return "正常"
	case model.StatusPartial:
		return "部分缺失"
	case model.StatusError:
		return "异常"
	case model.StatusPending:
		return "待采集"
	default:
		return status
	}
}

func viewMetric(s *model.Snapshot, metric string) string {
	if s == nil {
		return "—"
	}
	switch metric {
	case "views":
		return fmtCount(s.Views)
	case "replies":
		return fmtCount(s.Replies)
	case "downloads":
		return fmtCount(s.DownloadsTotal)
	default:
		return "—"
	}
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "—"
	}
	return t.In(time.Local).Format("2006-01-02 15:04:05")
}

func truncateDisplay(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
