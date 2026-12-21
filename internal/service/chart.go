package service

import (
	"context"
	"fmt"

	"klpbbs-stats/internal/chart"
	"klpbbs-stats/internal/model"
)

func (s *Service) RenderChart(ctx context.Context, tid int64, chartType, granularity, metric, format, themeName string) ([]byte, string, error) {
	if _, err := s.Store.GetThread(ctx, tid); err != nil {
		return nil, "", err
	}
	if chartType == "" {
		chartType = "line"
	}
	if metric == "" {
		metric = "views"
	}
	if format == "" {
		format = "svg"
	}
	if themeName == "" {
		themeName = "light"
	}
	loc, err := s.Location(ctx)
	if err != nil {
		return nil, "", err
	}
	req := chart.Request{
		ThreadID:    tid,
		Type:        chartType,
		Metric:      metric,
		Granularity: granularity,
		Format:      format,
		Theme:       themeName,
		Location:    loc,
	}
	switch chartType {
	case "line":
		snaps, err := s.Store.GetSnapshots(ctx, tid, nil, nil)
		if err != nil {
			return nil, "", err
		}
		req.Snapshots = snaps
	case "bar":
		if granularity == "" {
			granularity = model.GranularityDay
		}
		periods, err := s.Increments(ctx, tid, granularity, nil, nil)
		if err != nil {
			return nil, "", err
		}
		req.Granularity = granularity
		req.Periods = periods
	case "pie":
		latest, err := s.Store.GetLatestSnapshot(ctx, tid)
		if err != nil {
			return nil, "", err
		}
		if latest == nil {
			return nil, "", chart.ErrNoData
		}
		req.Attachments = latest.Attachments
	default:
		return nil, "", fmt.Errorf("图表类型只支持 line、bar 或 pie")
	}
	return chart.Render(req)
}
