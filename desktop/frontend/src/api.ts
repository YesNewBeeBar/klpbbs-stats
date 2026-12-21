import type {
  AddResult,
  Dashboard,
  Granularity,
  Increment,
  PeriodIncrement,
  PollOutcome,
  PollSummary,
  Settings,
  Snapshot,
  ThreadDetail,
  Token,
  TokenCreated,
} from './types';

function appBridge(): Record<string, (...args: unknown[]) => Promise<unknown>> {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error('未检测到桌面后端，请通过 Windows 桌面程序打开。');
  }
  return app;
}

export const api = {
  getDashboard: () => appBridge().GetDashboard() as Promise<Dashboard>,
  getThreadDetail: (tid: number) => appBridge().GetThreadDetail(tid) as Promise<ThreadDetail>,
  getHistory: (tid: number, limit = 5000) => appBridge().GetHistory(tid, limit) as Promise<Snapshot[]>,
  getIncrements: (tid: number, granularity: Granularity) =>
    appBridge().GetIncrements(tid, granularity) as Promise<PeriodIncrement[]>,
  addThread: (url: string) => appBridge().AddThread(url) as Promise<AddResult>,
  removeThread: (tid: number) => appBridge().RemoveThread(tid) as Promise<void>,
  pollThread: (tid: number) => appBridge().PollThread(tid) as Promise<PollOutcome>,
  pollAll: () => appBridge().PollAll() as Promise<PollSummary>,
  updateThreadInterval: (tid: number, seconds: number) =>
    appBridge().UpdateThreadInterval(tid, seconds) as Promise<void>,
  getSettings: () => appBridge().GetSettings() as Promise<Settings>,
  saveSettings: (settings: Settings) => appBridge().SaveSettings(settings) as Promise<Settings>,
  createToken: (name: string) => appBridge().CreateToken(name) as Promise<TokenCreated>,
  listTokens: () => appBridge().ListTokens() as Promise<Token[]>,
  revokeToken: (id: number) => appBridge().RevokeToken(id) as Promise<void>,
  saveExport: (tid: number, format: 'json' | 'csv') =>
    appBridge().SaveExport(tid, format) as Promise<string>,
  saveAllExport: () => appBridge().SaveAllExport() as Promise<string>,
  saveChart: (
    tid: number,
    chartType: 'line' | 'bar' | 'pie',
    granularity: Granularity,
    metric: string,
    format: 'png' | 'svg',
    theme: 'light' | 'dark',
  ) => appBridge().SaveChart(tid, chartType, granularity, metric, format, theme) as Promise<string>,
  quitApp: () => appBridge().QuitApp() as Promise<void>,
  onDataUpdated: (callback: () => void) => {
    const off = window.runtime?.EventsOn?.('data-updated', callback);
    return off ?? (() => undefined);
  },
};

export type { Increment };
