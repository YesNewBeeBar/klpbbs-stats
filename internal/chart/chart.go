package chart

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang/freetype/truetype"
	gchart "github.com/wcharczuk/go-chart/v2"
	"github.com/wcharczuk/go-chart/v2/drawing"

	"klpbbs-stats/internal/model"
)

const (
	width  = 960
	height = 540
)

var ErrNoData = errors.New("暂无可绘制的数据")

//go:embed assets/NotoSansSC-Chart.ttf
var fontBytes []byte

var (
	fontOnce sync.Once
	fontData *truetype.Font
	fontErr  error
)

func loadFont() (*truetype.Font, error) {
	fontOnce.Do(func() {
		fontData, fontErr = truetype.Parse(fontBytes)
	})
	return fontData, fontErr
}

type Request struct {
	ThreadID    int64
	Type        string
	Metric      string
	Granularity string
	Format      string
	Theme       string
	Snapshots   []model.Snapshot
	Periods     []model.PeriodIncrement
	Attachments []model.Attachment
	Location    *time.Location
}

type drawable interface {
	Render(rp gchart.RendererProvider, w io.Writer) error
}

type theme struct {
	background drawing.Color
	canvas     drawing.Color
	text       drawing.Color
	muted      drawing.Color
	grid       drawing.Color
	axis       drawing.Color
	primary    drawing.Color
	series     []drawing.Color
}

func themeFor(name string) theme {
	if name == "dark" {
		return theme{
			background: drawing.ColorFromHex("#121518"),
			canvas:     drawing.ColorFromHex("#121518"),
			text:       drawing.ColorFromHex("#f0f2f4"),
			muted:      drawing.ColorFromHex("#858d96"),
			grid:       drawing.ColorFromHex("#20252a"),
			axis:       drawing.ColorFromHex("#2a3036"),
			primary:    drawing.ColorFromHex("#d9dde2"),
			series: []drawing.Color{
				drawing.ColorFromHex("#e5e7eb"), drawing.ColorFromHex("#b6bdc6"), drawing.ColorFromHex("#8b949e"),
				drawing.ColorFromHex("#6b7480"), drawing.ColorFromHex("#525b66"), drawing.ColorFromHex("#414952"),
				drawing.ColorFromHex("#333b44"), drawing.ColorFromHex("#2a3139"),
			},
		}
	}
	return theme{
		background: drawing.ColorFromHex("#ffffff"),
		canvas:     drawing.ColorFromHex("#ffffff"),
		text:       drawing.ColorFromHex("#111315"),
		muted:      drawing.ColorFromHex("#747b84"),
		grid:       drawing.ColorFromHex("#eceef0"),
		axis:       drawing.ColorFromHex("#d6d9dd"),
		primary:    drawing.ColorFromHex("#1d2329"),
		series: []drawing.Color{
			drawing.ColorFromHex("#111315"), drawing.ColorFromHex("#4b5563"), drawing.ColorFromHex("#7b8490"),
			drawing.ColorFromHex("#a8b0b9"), drawing.ColorFromHex("#cbd1d8"), drawing.ColorFromHex("#dde1e6"),
			drawing.ColorFromHex("#e8ebef"), drawing.ColorFromHex("#f0f2f4"),
		},
	}
}

type palette struct {
	t theme
}

func (p palette) BackgroundColor() drawing.Color       { return p.t.background }
func (p palette) BackgroundStrokeColor() drawing.Color { return p.t.background }
func (p palette) CanvasColor() drawing.Color           { return p.t.canvas }
func (p palette) CanvasStrokeColor() drawing.Color     { return p.t.grid }
func (p palette) AxisStrokeColor() drawing.Color       { return p.t.axis }
func (p palette) TextColor() drawing.Color             { return p.t.text }
func (p palette) GetSeriesColor(index int) drawing.Color {
	if len(p.t.series) == 0 {
		return p.t.primary
	}
	return p.t.series[index%len(p.t.series)]
}

func Render(req Request) ([]byte, string, error) {
	if req.Type == "" {
		req.Type = "line"
	}
	if req.Metric == "" {
		req.Metric = "views"
	}
	if req.Format == "" {
		req.Format = "svg"
	}
	if req.Theme == "" {
		req.Theme = "light"
	}
	if req.Location == nil {
		req.Location = time.UTC
	}
	switch req.Format {
	case "png", "svg":
	default:
		return nil, "", fmt.Errorf("图表格式只支持 png 或 svg")
	}
	font, err := loadFont()
	if err != nil {
		return nil, "", fmt.Errorf("加载图表字体失败：%w", err)
	}
	th := themeFor(req.Theme)
	var item drawable
	switch req.Type {
	case "line":
		item, err = buildLine(req, font, th)
	case "bar":
		item, err = buildBar(req, font, th)
	case "pie":
		item, err = buildPie(req, font, th)
	default:
		return nil, "", fmt.Errorf("图表类型只支持 line、bar 或 pie")
	}
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	provider := gchart.SVG
	contentType := "image/svg+xml; charset=utf-8"
	if req.Format == "png" {
		provider = gchart.PNG
		contentType = "image/png"
	}
	if err := item.Render(provider, &buf); err != nil {
		return nil, "", fmt.Errorf("渲染图表失败：%w", err)
	}
	return buf.Bytes(), contentType, nil
}

func buildLine(req Request, font *truetype.Font, th theme) (drawable, error) {
	metric := metricName(req.Metric)
	if metric == "" {
		return nil, fmt.Errorf("不支持的指标：%s", req.Metric)
	}
	title := fmt.Sprintf("帖子 %d · %s趋势", req.ThreadID, metricLabel(req.Metric))
	color := metricColor(req.Metric, th)
	titleStyle := gchart.Style{Font: font, FontSize: 20, FontColor: th.text, Padding: gchart.Box{Top: 18, Left: 20, Right: 20, Bottom: 8}}

	var series []gchart.Series
	var current []time.Time
	var values []float64
	var allPoints []time.Time
	minY, maxY := math.Inf(1), math.Inf(-1)
	flush := func() {
		if len(current) == 0 {
			return
		}
		style := gchart.Style{StrokeColor: color, StrokeWidth: 2.5, DotColor: color, DotWidth: 3}
		series = append(series, gchart.TimeSeries{XValues: append([]time.Time(nil), current...), YValues: append([]float64(nil), values...), Style: style})
		current = nil
		values = nil
	}
	for _, snap := range req.Snapshots {
		v := snapshotMetric(snap, req.Metric)
		if v == nil {
			flush()
			continue
		}
		current = append(current, snap.CapturedAt)
		values = append(values, float64(*v))
		allPoints = append(allPoints, snap.CapturedAt)
		if float64(*v) < minY {
			minY = float64(*v)
		}
		if float64(*v) > maxY {
			maxY = float64(*v)
		}
	}
	flush()
	if len(series) == 0 {
		return nil, ErrNoData
	}
	yr, yticks := integerAxisRange(integerRange(minY, maxY, false))
	xFormat := "01-02"
	if len(allPoints) > 1 {
		span := allPoints[len(allPoints)-1].Sub(allPoints[0])
		if span < 10*time.Minute {
			xFormat = "15:04:05"
		} else if span < 48*time.Hour {
			xFormat = "01-02 15:04"
		}
	}
	ch := gchart.Chart{
		Title:        title,
		TitleStyle:   titleStyle,
		Width:        width,
		Height:       height,
		DPI:          96,
		Font:         font,
		ColorPalette: palette{t: th},
		Background:   gchart.Style{FillColor: th.background, StrokeColor: th.background},
		Canvas:       gchart.Style{FillColor: th.canvas, StrokeColor: th.grid, StrokeWidth: 1, Padding: gchart.Box{Top: 8, Left: 8, Right: 36, Bottom: 8}},
		XAxis: gchart.XAxis{
			Name:           "日期",
			NameStyle:      gchart.Style{Font: font, FontSize: 12, FontColor: th.muted},
			Style:          gchart.Style{Font: font, FontSize: 10, FontColor: th.muted, StrokeColor: th.axis},
			ValueFormatter: gchart.TimeValueFormatterWithFormat(xFormat),
			GridMajorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.6},
			GridMinorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.3},
		},
		YAxis: gchart.YAxis{
			NameStyle:      gchart.Style{Hidden: true},
			Style:          gchart.Style{Font: font, FontSize: 10, FontColor: th.muted, StrokeColor: th.axis},
			ValueFormatter: gchart.IntValueFormatter,
			Range:          &yr,
			Ticks:          yticks,
			GridMajorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.6},
			GridMinorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.3},
		},
		Series: series,
	}
	return ch, nil
}

func buildBar(req Request, font *truetype.Font, th theme) (drawable, error) {
	if metricName(req.Metric) == "" {
		return nil, fmt.Errorf("不支持的指标：%s", req.Metric)
	}
	granularity := req.Granularity
	if granularity == "" {
		granularity = model.GranularityDay
	}
	granLabel := granularityLabel(granularity)
	if granLabel == "" {
		return nil, fmt.Errorf("不支持的聚合粒度：%s", granularity)
	}
	title := fmt.Sprintf("帖子 %d · %s新增量（%s）", req.ThreadID, metricLabel(req.Metric), granLabel)
	color := metricColor(req.Metric, th)
	bars := make([]gchart.Value, 0, len(req.Periods))
	minY, maxY := math.Inf(1), math.Inf(-1)
	labelFormat := periodLabelFormat(req.Periods, granularity)
	for _, p := range req.Periods {
		v := periodMetric(p, req.Metric)
		if v == nil {
			continue
		}
		bars = append(bars, gchart.Value{
			Label: shortPeriodLabel(p, granularity, req.Location, labelFormat),
			Value: float64(*v),
			Style: gchart.Style{FillColor: color, StrokeColor: color, StrokeWidth: 0},
		})
		if float64(*v) < minY {
			minY = float64(*v)
		}
		if float64(*v) > maxY {
			maxY = float64(*v)
		}
	}
	if len(bars) == 0 {
		return nil, ErrNoData
	}
	yr, yticks := integerAxisRange(integerRange(minY, maxY, true))
	barWidth := 32
	if n := len(bars); n > 0 {
		available := width - 160
		barWidth = int(math.Floor(float64(available) / float64(n) * 0.68))
		if barWidth < 4 {
			barWidth = 4
		}
		if barWidth > 42 {
			barWidth = 42
		}
	}
	barSpacing := 6
	if len(bars) > 45 {
		barSpacing = 1
	}
	ch := gchart.BarChart{
		Title:        title,
		TitleStyle:   gchart.Style{Font: font, FontSize: 20, FontColor: th.text, Padding: gchart.Box{Top: 18, Left: 20, Right: 20, Bottom: 8}},
		Width:        width,
		Height:       height,
		DPI:          96,
		Font:         font,
		ColorPalette: palette{t: th},
		Background:   gchart.Style{FillColor: th.background, StrokeColor: th.background},
		Canvas:       gchart.Style{FillColor: th.canvas, StrokeColor: th.grid, StrokeWidth: 1, Padding: gchart.Box{Top: 8, Left: 8, Right: 36, Bottom: 8}},
		BarWidth:     barWidth,
		BarSpacing:   barSpacing,
		XAxis:        gchart.Style{Font: font, FontSize: 10, FontColor: th.muted, StrokeColor: th.axis},
		YAxis: gchart.YAxis{
			NameStyle:      gchart.Style{Hidden: true},
			Style:          gchart.Style{Font: font, FontSize: 10, FontColor: th.muted, StrokeColor: th.axis},
			ValueFormatter: gchart.IntValueFormatter,
			Range:          &yr,
			Ticks:          yticks,
			GridMajorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.6},
			GridMinorStyle: gchart.Style{StrokeColor: th.grid, StrokeWidth: 0.3},
		},
		Bars: bars,
	}
	return ch, nil
}

func buildPie(req Request, font *truetype.Font, th theme) (drawable, error) {
	title := fmt.Sprintf("帖子 %d · 附件下载占比", req.ThreadID)
	values := make([]gchart.Value, 0, len(req.Attachments))
	var total int64
	for _, a := range req.Attachments {
		if a.Downloads != nil && *a.Downloads > 0 {
			total += *a.Downloads
		}
	}
	for _, a := range req.Attachments {
		if a.Downloads == nil || *a.Downloads <= 0 {
			continue
		}
		pct := float64(*a.Downloads) / float64(total) * 100
		label := fmt.Sprintf("附件 %d", a.AID)
		if pct < 2 {
			label = ""
		} else if pct < 10 {
			label = fmt.Sprintf("附件 %d %.1f%%", a.AID, pct)
		} else {
			label = fmt.Sprintf("附件 %d %.0f%%", a.AID, pct)
		}
		values = append(values, gchart.Value{
			Label: label,
			Value: float64(*a.Downloads),
		})
	}
	if len(values) == 0 {
		return nil, ErrNoData
	}
	ch := gchart.PieChart{
		Title:        title,
		TitleStyle:   gchart.Style{Hidden: true},
		Width:        width,
		Height:       height,
		DPI:          96,
		Font:         font,
		ColorPalette: palette{t: th},
		Background:   gchart.Style{FillColor: th.background, StrokeColor: th.background, Padding: gchart.Box{Top: 74, Left: 46, Right: 46, Bottom: 26}},
		Canvas:       gchart.Style{FillColor: th.canvas, StrokeColor: th.grid, StrokeWidth: 1},
		SliceStyle:   gchart.Style{Font: font, FontSize: 12, FontColor: th.text},
		Values:       values,
		Elements: []gchart.Renderable{
			func(r gchart.Renderer, _ gchart.Box, _ gchart.Style) {
				r.SetFont(font)
				r.SetFontColor(th.text)
				r.SetFontSize(20)
				tb := r.MeasureText(title)
				r.Text(title, (width-tb.Width())/2, 34)
			},
		},
	}
	return ch, nil
}

func metricName(metric string) string {
	switch metric {
	case "views", "replies", "downloads":
		return metric
	default:
		return ""
	}
}

func metricLabel(metric string) string {
	switch metric {
	case "views":
		return "浏览量"
	case "replies":
		return "回复量"
	case "downloads":
		return "附件下载量"
	default:
		return metric
	}
}

func metricColor(metric string, th theme) drawing.Color {
	return th.primary
}

func granularityLabel(granularity string) string {
	switch granularity {
	case model.GranularityPoll:
		return "每次抓取"
	case model.GranularityDay:
		return "每日"
	case model.GranularityWeek:
		return "每周"
	case model.GranularityMonth:
		return "每月"
	default:
		return ""
	}
}

func snapshotMetric(s model.Snapshot, metric string) *int64 {
	switch metric {
	case "views":
		return s.Views
	case "replies":
		return s.Replies
	case "downloads":
		return s.DownloadsTotal
	default:
		return nil
	}
}

func periodMetric(p model.PeriodIncrement, metric string) *int64 {
	switch metric {
	case "views":
		return p.ViewsDelta
	case "replies":
		return p.RepliesDelta
	case "downloads":
		return p.DownloadsDelta
	default:
		return nil
	}
}

func periodLabelFormat(periods []model.PeriodIncrement, granularity string) string {
	if granularity != model.GranularityPoll || len(periods) < 2 {
		return "default"
	}
	span := periods[len(periods)-1].PeriodStart.Sub(periods[0].PeriodStart)
	if span < 24*time.Hour {
		return "seconds"
	}
	if span < 7*24*time.Hour {
		return "datetime"
	}
	return "date"
}

func shortPeriodLabel(p model.PeriodIncrement, granularity string, loc *time.Location, pollFormat string) string {
	if loc == nil {
		loc = time.UTC
	}
	start := p.PeriodStart.In(loc)
	switch granularity {
	case model.GranularityWeek:
		_, week := start.ISOWeek()
		return fmt.Sprintf("W%02d", week)
	case model.GranularityMonth:
		return start.Format("2006-01")
	case model.GranularityPoll:
		switch pollFormat {
		case "seconds":
			return start.Format("15:04:05")
		case "datetime":
			return start.Format("01-02 15:04")
		case "date":
			return start.Format("01-02")
		}
		return start.Format("01-02 15:04")
	default:
		return start.Format("01-02")
	}
}

func integerRange(minVal, maxVal float64, includeZero bool) gchart.ContinuousRange {
	if math.IsInf(minVal, 1) || math.IsInf(maxVal, -1) {
		return gchart.ContinuousRange{Min: 0, Max: 1}
	}
	if includeZero {
		minVal = 0
		if maxVal < 5 {
			maxVal = 5
		} else {
			maxVal = math.Ceil(maxVal * 1.1)
		}
		return gchart.ContinuousRange{Min: 0, Max: maxVal}
	}
	span := maxVal - minVal
	if span < 10 {
		center := (minVal + maxVal) / 2
		half := math.Max(5, span)
		minVal = math.Floor((center-half)/5) * 5
		maxVal = math.Ceil((center+half)/5) * 5
		if minVal < 0 {
			minVal = 0
		}
		if maxVal-minVal < 5 {
			maxVal = minVal + 5
		}
		return gchart.ContinuousRange{Min: minVal, Max: maxVal}
	}
	pad := math.Max(1, span*0.08)
	minVal -= pad
	maxVal += pad
	if minVal < 0 {
		minVal = 0
	}
	return gchart.ContinuousRange{Min: minVal, Max: maxVal}
}

// integerAxisRange 将自动留白后的范围对齐到整数刻度边界，并返回两端都在范围上的刻度。
// go-chart 在提供显式 Ticks 时会把坐标轴范围改成首尾刻度的值，
// 因此刻度必须覆盖完整的 Range，否则超出首尾刻度的折线/柱子会被裁掉。
func integerAxisRange(r gchart.ContinuousRange) (gchart.ContinuousRange, []gchart.Tick) {
	span := r.Max - r.Min
	if span <= 0 {
		return r, []gchart.Tick{{Value: r.Min, Label: commaInt(int64(math.Round(r.Min)))}}
	}
	step := niceStep(span / 5)
	if step < 1 {
		step = 1
	}
	minVal := math.Floor(r.Min/step) * step
	maxVal := math.Ceil(r.Max/step) * step
	if maxVal-minVal < step {
		maxVal = minVal + step
	}
	ticks := make([]gchart.Tick, 0, 10)
	for v := minVal; v <= maxVal+step*0.001; v += step {
		ticks = append(ticks, gchart.Tick{Value: v, Label: commaInt(int64(math.Round(v)))})
	}
	return gchart.ContinuousRange{Min: minVal, Max: maxVal}, ticks
}

func niceStep(raw float64) float64 {
	if raw <= 0 {
		return 1
	}
	magnitude := math.Pow(10, math.Floor(math.Log10(raw)))
	normalized := raw / magnitude
	switch {
	case normalized <= 1:
		return magnitude
	case normalized <= 2:
		return 2 * magnitude
	case normalized <= 5:
		return 5 * magnitude
	default:
		return 10 * magnitude
	}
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
