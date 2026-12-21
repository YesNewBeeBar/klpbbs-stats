package chart

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"klpbbs-stats/internal/model"
)

func ptr(v int64) *int64 { return &v }

func sampleRequest(kind, format string) Request {
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	return Request{
		ThreadID: 123,
		Type:     kind,
		Metric:   "views",
		Format:   format,
		Theme:    "light",
		Location: time.UTC,
		Snapshots: []model.Snapshot{
			{CapturedAt: t0, Views: ptr(100), Replies: ptr(5), DownloadsTotal: ptr(10), Attachments: []model.Attachment{{AID: 1, Filename: "a.zip", Downloads: ptr(10)}}},
			{CapturedAt: t0.Add(time.Hour), Views: ptr(140), Replies: ptr(8), DownloadsTotal: ptr(16), Attachments: []model.Attachment{{AID: 1, Filename: "a.zip", Downloads: ptr(16)}}},
			{CapturedAt: t0.Add(2 * time.Hour), Views: ptr(180), Replies: ptr(8), DownloadsTotal: ptr(20), Attachments: []model.Attachment{{AID: 1, Filename: "a.zip", Downloads: ptr(20)}}},
		},
		Periods: []model.PeriodIncrement{
			{PeriodStart: t0, PeriodEnd: t0.Add(time.Hour), Label: "2026-12-20", ViewsDelta: ptr(40), RepliesDelta: ptr(3), DownloadsDelta: ptr(6)},
			{PeriodStart: t0.Add(24 * time.Hour), PeriodEnd: t0.Add(48 * time.Hour), Label: "2026-12-21", ViewsDelta: ptr(0), RepliesDelta: ptr(0), DownloadsDelta: ptr(0)},
		},
		Attachments: []model.Attachment{
			{AID: 1, Filename: "a.zip", Downloads: ptr(16)},
			{AID: 2, Filename: "b.zip", Downloads: ptr(4)},
			{AID: 3, Filename: "c.zip", Downloads: ptr(0)},
		},
	}
}

func TestRenderAllChartTypesAndFormats(t *testing.T) {
	for _, kind := range []string{"line", "bar", "pie"} {
		for _, format := range []string{"png", "svg"} {
			data, contentType, err := Render(sampleRequest(kind, format))
			if err != nil {
				t.Fatalf("Render(%s,%s): %v", kind, format, err)
			}
			if len(data) == 0 {
				t.Fatalf("Render(%s,%s) returned empty output", kind, format)
			}
			if format == "png" {
				if !bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}) {
					t.Fatalf("Render(%s,png) is not a PNG", kind)
				}
				if contentType != "image/png" {
					t.Fatalf("png content type = %q", contentType)
				}
			} else {
				if !bytes.Contains(data, []byte("<svg")) {
					t.Fatalf("Render(%s,svg) is not SVG", kind)
				}
				if contentType != "image/svg+xml; charset=utf-8" {
					t.Fatalf("svg content type = %q", contentType)
				}
			}
		}
	}
}

func TestRenderNoData(t *testing.T) {
	for _, kind := range []string{"line", "bar", "pie"} {
		_, _, err := Render(Request{ThreadID: 1, Type: kind, Metric: "views", Format: "svg", Location: time.UTC})
		if !errors.Is(err, ErrNoData) {
			t.Fatalf("Render(%s) error = %v, want ErrNoData", kind, err)
		}
	}
}

func TestRenderRejectsInvalidArguments(t *testing.T) {
	cases := []Request{
		{Type: "donut", Format: "svg"},
		{Type: "line", Format: "gif"},
		{Type: "line", Format: "svg", Metric: "likes"},
		{Type: "bar", Format: "svg", Metric: "views", Granularity: "hour"},
	}
	for _, req := range cases {
		if _, _, err := Render(req); err == nil {
			t.Fatalf("expected error for %+v", req)
		}
	}
}

func TestRenderLineSplitsOnMissingValues(t *testing.T) {
	req := sampleRequest("line", "svg")
	req.Snapshots[1].Views = nil
	data, _, err := Render(req)
	if err != nil {
		t.Fatalf("Render line with gap: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("empty svg")
	}
}
