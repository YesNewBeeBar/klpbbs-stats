package model

import "time"

const (
	StatusPending = "pending"
	StatusOK      = "ok"
	StatusPartial = "partial"
	StatusError   = "error"

	GranularityPoll  = "poll"
	GranularityDay   = "day"
	GranularityWeek  = "week"
	GranularityMonth = "month"
)

type Thread struct {
	ID                  int64      `json:"id"`
	URL                 string     `json:"url"`
	Title               string     `json:"title"`
	IntervalSeconds     int        `json:"interval_seconds"`
	Status              string     `json:"status"`
	LastAttemptAt       *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	RetryPending        bool       `json:"-"`
	NextPollAt          time.Time  `json:"next_poll_at"`
	CreatedAt           time.Time  `json:"created_at"`
}

type Attachment struct {
	AID       int64  `json:"aid"`
	Filename  string `json:"filename"`
	SizeText  string `json:"size_text,omitempty"`
	Downloads *int64 `json:"downloads"`
}

type Snapshot struct {
	ID             int64        `json:"id"`
	ThreadID       int64        `json:"thread_id"`
	CapturedAt     time.Time    `json:"captured_at"`
	Status         string       `json:"status"`
	Source         string       `json:"source"`
	Views          *int64       `json:"views"`
	Replies        *int64       `json:"replies"`
	DownloadsTotal *int64       `json:"downloads_total"`
	Attachments    []Attachment `json:"attachments"`
	Warnings       []string     `json:"warnings,omitempty"`
}

type AttachmentDelta struct {
	AID       int64  `json:"aid"`
	Filename  string `json:"filename"`
	Delta     *int64 `json:"delta"`
	RawChange *int64 `json:"raw_change"`
	Anomaly   bool   `json:"anomaly"`
	Baseline  bool   `json:"baseline"`
}

type Increment struct {
	SnapshotID         int64             `json:"snapshot_id"`
	ThreadID           int64             `json:"thread_id"`
	CapturedAt         time.Time         `json:"captured_at"`
	ViewsDelta         *int64            `json:"views_delta"`
	RepliesDelta       *int64            `json:"replies_delta"`
	DownloadsDelta     *int64            `json:"downloads_delta"`
	ViewsRawChange     *int64            `json:"views_raw_change"`
	RepliesRawChange   *int64            `json:"replies_raw_change"`
	DownloadsRawChange *int64            `json:"downloads_raw_change"`
	ViewsAnomaly       bool              `json:"views_anomaly"`
	RepliesAnomaly     bool              `json:"replies_anomaly"`
	DownloadsAnomaly   bool              `json:"downloads_anomaly"`
	Attachments        []AttachmentDelta `json:"attachments,omitempty"`
}

type PeriodIncrement struct {
	PeriodStart      time.Time `json:"period_start"`
	PeriodEnd        time.Time `json:"period_end"`
	Label            string    `json:"label"`
	InProgress       bool      `json:"in_progress"`
	PollCount        int       `json:"poll_count"`
	ViewsDelta       *int64    `json:"views_delta"`
	RepliesDelta     *int64    `json:"replies_delta"`
	DownloadsDelta   *int64    `json:"downloads_delta"`
	ViewsPartial     bool      `json:"views_partial,omitempty"`
	RepliesPartial   bool      `json:"replies_partial,omitempty"`
	DownloadsPartial bool      `json:"downloads_partial,omitempty"`
}

type ThreadView struct {
	Thread          Thread     `json:"thread"`
	LatestSnapshot  *Snapshot  `json:"latest_snapshot"`
	LatestIncrement *Increment `json:"latest_increment"`
}

type Settings struct {
	DefaultIntervalSeconds int    `json:"default_interval_seconds"`
	Timezone               string `json:"timezone"`
	APIListen              string `json:"api_listen"`
	APIPublicRead          bool   `json:"api_public_read"`
	APIAllowOrigins        string `json:"api_allow_origins"`
	APIRateLimitPerMinute  int    `json:"api_rate_limit_per_minute"`
	APIEnabled             bool   `json:"api_enabled"`
	AutoStart              bool   `json:"auto_start"`
}

func DefaultSettings() Settings {
	return Settings{
		DefaultIntervalSeconds: 3600,
		Timezone:               "Asia/Shanghai",
		APIListen:              "127.0.0.1:8787",
		APIPublicRead:          false,
		APIAllowOrigins:        "*",
		APIRateLimitPerMinute:  120,
		APIEnabled:             false,
		AutoStart:              false,
	}
}

type Token struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type ExportThread struct {
	Thread     Thread      `json:"thread"`
	Snapshots  []Snapshot  `json:"snapshots"`
	Increments []Increment `json:"increments"`
}
