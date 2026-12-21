package aggregate

import (
	"fmt"
	"sort"
	"time"

	"klpbbs-stats/internal/model"
)

type Baseline struct {
	Views               *int64
	Replies             *int64
	DownloadsTotal      *int64
	PreviousAttachments map[int64]model.Attachment
	HasPrevious         bool
	AttachmentLastKnown map[int64]*int64
}

// ComputeIncrement applies the agreed non-negative delta rules. A missing
// observation is never treated as zero; a newly appeared attachment only
// establishes a baseline instead of contributing its historical total.
func ComputeIncrement(snap *model.Snapshot, base Baseline) model.Increment {
	inc := model.Increment{
		ThreadID:   snap.ThreadID,
		CapturedAt: snap.CapturedAt,
	}
	inc.ViewsDelta, inc.ViewsRawChange, inc.ViewsAnomaly = metricDelta(snap.Views, base.Views)
	inc.RepliesDelta, inc.RepliesRawChange, inc.RepliesAnomaly = metricDelta(snap.Replies, base.Replies)

	attachmentDeltas := make([]model.AttachmentDelta, 0, len(snap.Attachments))
	var sumDelta int64
	anyAttachmentAnomaly := false
	allAttachmentDeltasKnown := true
	for _, a := range snap.Attachments {
		d := model.AttachmentDelta{AID: a.AID, Filename: a.Filename}
		if a.Downloads == nil {
			allAttachmentDeltasKnown = false
			attachmentDeltas = append(attachmentDeltas, d)
			continue
		}
		prev, inPrevious := base.PreviousAttachments[a.AID]
		if !inPrevious {
			zero := int64(0)
			d.Delta = &zero
			d.RawChange = &zero
			d.Baseline = true
			attachmentDeltas = append(attachmentDeltas, d)
			sumDelta += 0
			continue
		}
		last := prev.Downloads
		if last == nil {
			last = base.AttachmentLastKnown[a.AID]
		}
		if last == nil {
			zero := int64(0)
			d.Delta = &zero
			d.RawChange = &zero
			d.Baseline = true
			attachmentDeltas = append(attachmentDeltas, d)
			continue
		}
		raw := *a.Downloads - *last
		d.RawChange = &raw
		if raw < 0 {
			zero := int64(0)
			d.Delta = &zero
			d.Anomaly = true
			anyAttachmentAnomaly = true
		} else {
			delta := raw
			d.Delta = &delta
			sumDelta += delta
		}
		attachmentDeltas = append(attachmentDeltas, d)
	}
	inc.Attachments = attachmentDeltas

	if snap.DownloadsTotal == nil {
		inc.DownloadsDelta = nil
		inc.DownloadsRawChange = nil
		inc.DownloadsAnomaly = anyAttachmentAnomaly
	} else if base.DownloadsTotal == nil || !base.HasPrevious {
		zero := int64(0)
		inc.DownloadsDelta = &zero
		inc.DownloadsRawChange = &zero
		inc.DownloadsAnomaly = false
	} else {
		if allAttachmentDeltasKnown {
			delta := sumDelta
			inc.DownloadsDelta = &delta
		} else {
			inc.DownloadsDelta = nil
		}
		raw := *snap.DownloadsTotal - *base.DownloadsTotal
		inc.DownloadsRawChange = &raw
		inc.DownloadsAnomaly = anyAttachmentAnomaly
	}
	return inc
}

func metricDelta(current, last *int64) (delta, raw *int64, anomaly bool) {
	if current == nil {
		return nil, nil, false
	}
	if last == nil {
		zero := int64(0)
		return &zero, &zero, false
	}
	rawValue := *current - *last
	raw = &rawValue
	if rawValue < 0 {
		zero := int64(0)
		return &zero, raw, true
	}
	deltaValue := rawValue
	return &deltaValue, raw, false
}

type bucket struct {
	start, end time.Time
	label      string
	pollCount  int

	viewsSum, repliesSum, downloadsSum             int64
	viewsCount, repliesCount, downloadsCount       int
	viewsMissing, repliesMissing, downloadsMissing int
}

// Aggregate turns per-poll increments into calendar periods in loc. Only
// periods that contain at least one poll are returned; a period with no
// successful collection is a gap, not zero.
func Aggregate(increments []model.Increment, granularity string, loc *time.Location, now time.Time) ([]model.PeriodIncrement, error) {
	if loc == nil {
		loc = time.UTC
	}
	if granularity == model.GranularityPoll {
		out := make([]model.PeriodIncrement, 0, len(increments))
		for _, inc := range increments {
			out = append(out, model.PeriodIncrement{
				PeriodStart:    inc.CapturedAt,
				PeriodEnd:      inc.CapturedAt,
				Label:          inc.CapturedAt.In(loc).Format("2006-01-02 15:04:05"),
				PollCount:      1,
				ViewsDelta:     inc.ViewsDelta,
				RepliesDelta:   inc.RepliesDelta,
				DownloadsDelta: inc.DownloadsDelta,
			})
		}
		return out, nil
	}
	if granularity != model.GranularityDay && granularity != model.GranularityWeek && granularity != model.GranularityMonth {
		return nil, fmt.Errorf("不支持的聚合粒度：%s", granularity)
	}
	buckets := map[int64]*bucket{}
	for _, inc := range increments {
		start, end, label := periodBounds(inc.CapturedAt, granularity, loc)
		b := buckets[start.Unix()]
		if b == nil {
			b = &bucket{start: start, end: end, label: label}
			buckets[start.Unix()] = b
		}
		b.pollCount++
		addDelta(&b.viewsSum, &b.viewsCount, &b.viewsMissing, inc.ViewsDelta)
		addDelta(&b.repliesSum, &b.repliesCount, &b.repliesMissing, inc.RepliesDelta)
		addDelta(&b.downloadsSum, &b.downloadsCount, &b.downloadsMissing, inc.DownloadsDelta)
	}
	keys := make([]int64, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	nowLocal := now.In(loc)
	out := make([]model.PeriodIncrement, 0, len(keys))
	for _, key := range keys {
		b := buckets[key]
		period := model.PeriodIncrement{
			PeriodStart:      b.start,
			PeriodEnd:        b.end,
			Label:            b.label,
			InProgress:       !nowLocal.Before(b.start) && nowLocal.Before(b.end),
			PollCount:        b.pollCount,
			ViewsPartial:     b.viewsMissing > 0,
			RepliesPartial:   b.repliesMissing > 0,
			DownloadsPartial: b.downloadsMissing > 0,
		}
		if b.viewsCount > 0 {
			period.ViewsDelta = int64Ptr(b.viewsSum)
		}
		if b.repliesCount > 0 {
			period.RepliesDelta = int64Ptr(b.repliesSum)
		}
		if b.downloadsCount > 0 {
			period.DownloadsDelta = int64Ptr(b.downloadsSum)
		}
		out = append(out, period)
	}
	return out, nil
}

func addDelta(sum *int64, count, missing *int, delta *int64) {
	if delta == nil {
		(*missing)++
		return
	}
	*sum += *delta
	(*count)++
}

func periodBounds(t time.Time, granularity string, loc *time.Location) (time.Time, time.Time, string) {
	local := t.In(loc)
	year, month, day := local.Date()
	start := time.Date(year, month, day, 0, 0, 0, 0, loc)
	switch granularity {
	case model.GranularityWeek:
		offset := (int(start.Weekday()) + 6) % 7
		start = start.AddDate(0, 0, -offset)
		end := start.AddDate(0, 0, 7)
		isoYear, isoWeek := start.ISOWeek()
		return start, end, fmt.Sprintf("%d-W%02d", isoYear, isoWeek)
	case model.GranularityMonth:
		start = time.Date(year, month, 1, 0, 0, 0, 0, loc)
		return start, start.AddDate(0, 1, 0), start.Format("2006-01")
	default:
		return start, start.AddDate(0, 0, 1), start.Format("2006-01-02")
	}
}

func int64Ptr(v int64) *int64 {
	return &v
}
