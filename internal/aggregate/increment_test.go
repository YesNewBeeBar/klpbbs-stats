package aggregate

import (
	"testing"
	"time"

	"klpbbs-stats/internal/model"
)

func i64(v int64) *int64 { return &v }

func TestComputeIncrementBaselineAndGrowth(t *testing.T) {
	first := &model.Snapshot{
		ThreadID:       1,
		CapturedAt:     time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC),
		Views:          i64(100),
		Replies:        i64(10),
		DownloadsTotal: i64(15),
		Attachments: []model.Attachment{
			{AID: 1, Filename: "a.zip", Downloads: i64(10)},
			{AID: 2, Filename: "b.zip", Downloads: i64(5)},
		},
	}
	base := ComputeIncrement(first, Baseline{})
	if base.ViewsDelta == nil || *base.ViewsDelta != 0 || base.ViewsRawChange == nil || *base.ViewsRawChange != 0 {
		t.Fatalf("baseline views = %+v", base)
	}
	if base.DownloadsDelta == nil || *base.DownloadsDelta != 0 || *base.DownloadsRawChange != 0 {
		t.Fatalf("baseline downloads = %+v", base)
	}
	for _, a := range base.Attachments {
		if !a.Baseline || a.Delta == nil || *a.Delta != 0 {
			t.Fatalf("baseline attachment = %+v", a)
		}
	}

	second := &model.Snapshot{
		ThreadID:       1,
		CapturedAt:     time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC),
		Views:          i64(120),
		Replies:        i64(12),
		DownloadsTotal: i64(25),
		Attachments: []model.Attachment{
			{AID: 1, Filename: "a.zip", Downloads: i64(13)},
			{AID: 2, Filename: "b.zip", Downloads: i64(5)},
			{AID: 3, Filename: "new.zip", Downloads: i64(7)},
		},
	}
	inc := ComputeIncrement(second, Baseline{
		Views:          i64(100),
		Replies:        i64(10),
		DownloadsTotal: i64(15),
		PreviousAttachments: map[int64]model.Attachment{
			1: {AID: 1, Downloads: i64(10)},
			2: {AID: 2, Downloads: i64(5)},
		},
		HasPrevious: true,
	})
	if *inc.ViewsDelta != 20 || *inc.RepliesDelta != 2 {
		t.Fatalf("growth = %+v", inc)
	}
	if inc.DownloadsDelta == nil || *inc.DownloadsDelta != 3 {
		t.Fatalf("downloads delta = %v, want 3 (new attachment must not count its 7 historical downloads)", inc.DownloadsDelta)
	}
	if inc.DownloadsRawChange == nil || *inc.DownloadsRawChange != 10 {
		t.Fatalf("downloads raw = %v, want 10", inc.DownloadsRawChange)
	}
	newDelta := inc.Attachments[2]
	if !newDelta.Baseline || *newDelta.Delta != 0 {
		t.Fatalf("new attachment = %+v", newDelta)
	}
}

func TestComputeIncrementCounterDropAndMissing(t *testing.T) {
	prev := map[int64]model.Attachment{
		1: {AID: 1, Downloads: i64(13)},
		2: {AID: 2, Downloads: i64(5)},
	}
	base := Baseline{
		Views:               i64(120),
		Replies:             i64(12),
		DownloadsTotal:      i64(18),
		PreviousAttachments: prev,
		HasPrevious:         true,
	}
	dropped := &model.Snapshot{
		ThreadID:       1,
		CapturedAt:     time.Now().UTC(),
		Views:          i64(110),
		Replies:        i64(12),
		DownloadsTotal: i64(17),
		Attachments: []model.Attachment{
			{AID: 1, Downloads: i64(12)},
			{AID: 2, Downloads: i64(5)},
		},
	}
	inc := ComputeIncrement(dropped, base)
	if !inc.ViewsAnomaly || *inc.ViewsDelta != 0 || *inc.ViewsRawChange != -10 {
		t.Fatalf("views drop = %+v", inc)
	}
	if inc.RepliesAnomaly || *inc.RepliesDelta != 0 || *inc.RepliesRawChange != 0 {
		t.Fatalf("replies = %+v", inc)
	}
	if !inc.DownloadsAnomaly || *inc.DownloadsDelta != 0 || *inc.DownloadsRawChange != -1 {
		t.Fatalf("downloads drop = %+v", inc)
	}
	if !inc.Attachments[0].Anomaly || *inc.Attachments[0].Delta != 0 || *inc.Attachments[0].RawChange != -1 {
		t.Fatalf("attachment drop = %+v", inc.Attachments[0])
	}
	if inc.Attachments[1].Anomaly || *inc.Attachments[1].Delta != 0 {
		t.Fatalf("stable attachment = %+v", inc.Attachments[1])
	}

	missing := &model.Snapshot{
		ThreadID:       1,
		CapturedAt:     time.Now().UTC(),
		Views:          nil,
		Replies:        i64(13),
		DownloadsTotal: nil,
		Attachments: []model.Attachment{
			{AID: 1, Downloads: nil},
			{AID: 2, Downloads: i64(6)},
		},
	}
	incMissing := ComputeIncrement(missing, base)
	if incMissing.ViewsDelta != nil || incMissing.ViewsRawChange != nil || incMissing.ViewsAnomaly {
		t.Fatalf("missing views = %+v", incMissing)
	}
	if incMissing.DownloadsDelta != nil || incMissing.DownloadsRawChange != nil {
		t.Fatalf("missing downloads total should not be zero: %+v", incMissing)
	}
	if incMissing.Attachments[0].Delta != nil {
		t.Fatalf("missing attachment count should be nil: %+v", incMissing.Attachments[0])
	}
	if incMissing.Attachments[1].Delta == nil || *incMissing.Attachments[1].Delta != 1 {
		t.Fatalf("known attachment should still grow: %+v", incMissing.Attachments[1])
	}
}

func TestComputeIncrementRemovedAttachmentDoesNotSubtract(t *testing.T) {
	inc := ComputeIncrement(&model.Snapshot{
		ThreadID:       1,
		CapturedAt:     time.Now().UTC(),
		Views:          i64(100),
		Replies:        i64(10),
		DownloadsTotal: i64(16),
		Attachments:    []model.Attachment{{AID: 1, Downloads: i64(16)}},
	}, Baseline{
		Views:          i64(100),
		Replies:        i64(10),
		DownloadsTotal: i64(20),
		PreviousAttachments: map[int64]model.Attachment{
			1: {AID: 1, Downloads: i64(13)},
			2: {AID: 2, Downloads: i64(7)},
		},
		HasPrevious: true,
	})
	if inc.DownloadsDelta == nil || *inc.DownloadsDelta != 3 {
		t.Fatalf("removed attachment must not subtract from new downloads: %+v", inc)
	}
	if inc.DownloadsAnomaly {
		t.Fatalf("removal is a set change, not a counter anomaly: %+v", inc)
	}
}

func TestAggregatePeriods(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	inc := []model.Increment{
		{CapturedAt: time.Date(2026, 12, 20, 15, 30, 0, 0, time.UTC), ViewsDelta: i64(5), RepliesDelta: i64(1), DownloadsDelta: i64(2)},
		{CapturedAt: time.Date(2026, 12, 20, 16, 30, 0, 0, time.UTC), ViewsDelta: i64(7), RepliesDelta: nil, DownloadsDelta: i64(0)},
		{CapturedAt: time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC), ViewsDelta: i64(8), RepliesDelta: i64(2), DownloadsDelta: i64(3)},
	}
	now := time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)

	days, err := Aggregate(inc, model.GranularityDay, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 {
		t.Fatalf("days = %d, want 2: %+v", len(days), days)
	}
	if days[0].Label != "2026-12-20" || days[0].InProgress || *days[0].ViewsDelta != 5 {
		t.Fatalf("first day = %+v", days[0])
	}
	if days[1].Label != "2026-12-21" || !days[1].InProgress || *days[1].ViewsDelta != 15 || days[1].PollCount != 2 {
		t.Fatalf("second day = %+v", days[1])
	}
	if days[1].RepliesDelta == nil || *days[1].RepliesDelta != 2 || !days[1].RepliesPartial {
		t.Fatalf("replies aggregation should sum known values and flag partial: %+v", days[1])
	}
	if days[1].DownloadsDelta == nil || *days[1].DownloadsDelta != 3 {
		t.Fatalf("downloads aggregation = %+v", days[1])
	}

	weeks, err := Aggregate(inc, model.GranularityWeek, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(weeks) != 2 || weeks[0].Label != "2026-W51" || weeks[1].Label != "2026-W52" {
		t.Fatalf("weeks = %+v", weeks)
	}
	if !weeks[1].InProgress {
		t.Fatalf("current week should be in progress: %+v", weeks[1])
	}

	months, err := Aggregate(inc, model.GranularityMonth, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(months) != 1 || months[0].Label != "2026-12" || months[0].PollCount != 3 || !months[0].InProgress {
		t.Fatalf("months = %+v", months)
	}

	polls, err := Aggregate(inc, model.GranularityPoll, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(polls) != 3 || polls[0].PollCount != 1 || polls[0].InProgress {
		t.Fatalf("polls = %+v", polls)
	}
	if polls[0].Label != "2026-12-20 23:30:00" {
		t.Fatalf("poll label should use configured timezone: %q", polls[0].Label)
	}
}

func TestAggregateAllMissingMetricIsNilNotZero(t *testing.T) {
	inc := []model.Increment{{CapturedAt: time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC), ViewsDelta: nil, RepliesDelta: i64(0), DownloadsDelta: nil}}
	out, err := Aggregate(inc, model.GranularityDay, time.UTC, time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].ViewsDelta != nil || out[0].DownloadsDelta != nil || !out[0].ViewsPartial {
		t.Fatalf("all-missing metric must stay nil: %+v", out)
	}
	if out[0].RepliesDelta == nil || *out[0].RepliesDelta != 0 {
		t.Fatalf("observed zero must stay zero: %+v", out[0])
	}
}

func TestAggregateRejectsUnknownGranularity(t *testing.T) {
	if _, err := Aggregate(nil, "hour", time.UTC, time.Now()); err == nil {
		t.Fatalf("expected error for unknown granularity")
	}
}
