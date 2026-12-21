export type ThreadStatus = 'pending' | 'ok' | 'partial' | 'error';
export type Granularity = 'poll' | 'day' | 'week' | 'month';
export type Metric = 'views' | 'replies' | 'downloads';

export interface Thread {
  id: number;
  url: string;
  title: string;
  interval_seconds: number;
  status: ThreadStatus;
  last_attempt_at?: string;
  last_success_at?: string;
  last_error?: string;
  consecutive_failures: number;
  next_poll_at: string;
  created_at: string;
}

export interface Attachment {
  aid: number;
  filename: string;
  size_text?: string;
  downloads: number | null;
}

export interface Snapshot {
  id: number;
  thread_id: number;
  captured_at: string;
  status: 'ok' | 'partial';
  source: 'mobile' | 'desktop';
  views: number | null;
  replies: number | null;
  downloads_total: number | null;
  attachments: Attachment[];
  warnings?: string[];
}

export interface AttachmentDelta {
  aid: number;
  filename: string;
  delta: number | null;
  raw_change: number | null;
  anomaly: boolean;
  baseline: boolean;
}

export interface Increment {
  snapshot_id: number;
  thread_id: number;
  captured_at: string;
  views_delta: number | null;
  replies_delta: number | null;
  downloads_delta: number | null;
  views_raw_change: number | null;
  replies_raw_change: number | null;
  downloads_raw_change: number | null;
  views_anomaly: boolean;
  replies_anomaly: boolean;
  downloads_anomaly: boolean;
  attachments?: AttachmentDelta[];
}

export interface PeriodIncrement {
  period_start: string;
  period_end: string;
  label: string;
  in_progress: boolean;
  poll_count: number;
  views_delta: number | null;
  replies_delta: number | null;
  downloads_delta: number | null;
  views_partial?: boolean;
  replies_partial?: boolean;
  downloads_partial?: boolean;
}

export interface ThreadView {
  thread: Thread;
  latest_snapshot: Snapshot | null;
  latest_increment: Increment | null;
}

export interface Settings {
  default_interval_seconds: number;
  timezone: string;
  api_listen: string;
  api_public_read: boolean;
  api_allow_origins: string;
  api_rate_limit_per_minute: number;
  api_enabled: boolean;
  auto_start: boolean;
}

export interface Token {
  id: number;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at?: string;
  revoked_at?: string;
}

export interface TokenCreated {
  token: string;
  info: Token;
}

export interface Dashboard {
  views: ThreadView[];
  settings: Settings;
  api_running: boolean;
  now: string;
}

export interface ThreadDetail {
  view: ThreadView;
  history: Snapshot[];
  increments: Increment[];
}

export interface AddResult {
  view: ThreadView;
  warning?: string;
}

export interface PollOutcome {
  thread: Thread;
  snapshot?: Snapshot;
  increment?: Increment;
}

export interface PollSummary {
  total: number;
  succeeded: number;
  failed: number;
  errors?: string[];
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: Record<string, (...args: unknown[]) => Promise<unknown>>;
      };
    };
    runtime?: {
      EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => () => void;
    };
  }
}
