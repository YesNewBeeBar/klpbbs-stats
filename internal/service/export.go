package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"klpbbs-stats/internal/model"
)

func (s *Service) ExportThread(ctx context.Context, tid int64) (model.ExportThread, error) {
	thread, err := s.Store.GetThread(ctx, tid)
	if err != nil {
		return model.ExportThread{}, err
	}
	snapshots, err := s.Store.GetSnapshots(ctx, tid, nil, nil)
	if err != nil {
		return model.ExportThread{}, err
	}
	increments, err := s.Store.GetIncrements(ctx, tid, nil, nil)
	if err != nil {
		return model.ExportThread{}, err
	}
	if snapshots == nil {
		snapshots = []model.Snapshot{}
	}
	if increments == nil {
		increments = []model.Increment{}
	}
	return model.ExportThread{Thread: thread, Snapshots: snapshots, Increments: increments}, nil
}

func (s *Service) ExportAll(ctx context.Context) ([]model.ExportThread, error) {
	threads, err := s.Store.ListThreads(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.ExportThread, 0, len(threads))
	for _, thread := range threads {
		item, err := s.ExportThread(ctx, thread.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) SnapshotsCSV(ctx context.Context, tid int64) ([]byte, error) {
	thread, err := s.Store.GetThread(ctx, tid)
	if err != nil {
		return nil, err
	}
	snapshots, err := s.Store.GetSnapshots(ctx, tid, nil, nil)
	if err != nil {
		return nil, err
	}
	loc, err := s.Location(ctx)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{"thread_id", "title", "captured_at", "status", "source", "views", "replies", "downloads_total", "attachment_aid", "attachment_name", "attachment_size", "attachment_downloads"}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, snap := range snapshots {
		base := []string{
			strconv.FormatInt(tid, 10),
			thread.Title,
			snap.CapturedAt.In(loc).Format(time.RFC3339),
			snap.Status,
			snap.Source,
			formatOptionalInt(snap.Views),
			formatOptionalInt(snap.Replies),
			formatOptionalInt(snap.DownloadsTotal),
		}
		if len(snap.Attachments) == 0 {
			if err := w.Write(append(base, "", "", "", "")); err != nil {
				return nil, err
			}
			continue
		}
		for _, a := range snap.Attachments {
			row := append(append([]string(nil), base...),
				strconv.FormatInt(a.AID, 10),
				a.Filename,
				a.SizeText,
				formatOptionalInt(a.Downloads),
			)
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("生成 CSV 失败：%w", err)
	}
	return buf.Bytes(), nil
}

func formatOptionalInt(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}
