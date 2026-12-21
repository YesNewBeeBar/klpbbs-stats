import { useCallback, useEffect, useRef, useState } from 'react';
import {
  App as AntdApp,
  Button,
  ConfigProvider,
  Layout,
  Menu,
  Popconfirm,
  Spin,
  Tooltip,
  theme as antdTheme,
} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import {
  ApiOutlined,
  DashboardOutlined,
  PoweroffOutlined,
  ReloadOutlined,
  SettingOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import type { Dashboard, Granularity, Metric, PeriodIncrement, Snapshot } from './types';
import { api } from './api';
import { errorMessage } from './utils';
import { OverviewPage } from './pages/OverviewPage';
import { ThreadsPage } from './pages/ThreadsPage';
import { SettingsPage } from './pages/SettingsPage';
import { ThreadDrawer } from './components/ThreadDrawer';

const { Sider, Content } = Layout;

type PageKey = 'overview' | 'threads' | 'settings';

const pageMeta: Record<PageKey, { title: string; subtitle: string }> = {
  overview: { title: '数据总览', subtitle: '对比最近两次采集，查看累计值与新增量' },
  threads: { title: '帖子管理', subtitle: '管理跟踪链接、轮询间隔与采集状态' },
  settings: { title: '设置', subtitle: '轮询、时区、只读 HTTP API 与 Windows 启动选项' },
};

const monoFont = '"JetBrains Mono", "Cascadia Mono", "SFMono-Regular", Consolas, "Liberation Mono", monospace';
const sansFont = '"Inter", "Segoe UI Variable", "Segoe UI", "PingFang SC", "Microsoft YaHei", "Noto Sans SC", system-ui, sans-serif';

function useSystemDark(): boolean {
  const [dark, setDark] = useState<boolean>(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return true;
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  });
  useEffect(() => {
    const media = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!media) return;
    const handler = (event: MediaQueryListEvent) => setDark(event.matches);
    media.addEventListener('change', handler);
    return () => media.removeEventListener('change', handler);
  }, []);
  return dark;
}

function Root() {
  const dark = useSystemDark();
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  }, [dark]);

  return (
    <ConfigProvider
      locale={zhCN}
      theme={{
        algorithm: dark ? antdTheme.darkAlgorithm : antdTheme.defaultAlgorithm,
        token: {
          colorPrimary: dark ? '#5eead4' : '#0f766e',
          colorInfo: dark ? '#5eead4' : '#0f766e',
          colorSuccess: dark ? '#5eead4' : '#0f766e',
          colorWarning: dark ? '#d6a85a' : '#a16207',
          colorError: dark ? '#e07a7a' : '#b91c1c',
          colorLink: dark ? '#8fe3d6' : '#0f766e',
          colorTextBase: dark ? '#f0f2f4' : '#111315',
          colorBgBase: dark ? '#0b0d0f' : '#f4f5f6',
          colorBgContainer: dark ? '#121518' : '#ffffff',
          colorBgElevated: dark ? '#181b1f' : '#ffffff',
          colorBorder: dark ? 'rgba(255,255,255,0.10)' : 'rgba(17,19,21,0.10)',
          colorBorderSecondary: dark ? 'rgba(255,255,255,0.06)' : 'rgba(17,19,21,0.06)',
          borderRadius: 10,
          controlHeight: 36,
          fontSize: 13,
          fontFamily: sansFont,
          boxShadowSecondary: dark ? '0 12px 30px rgba(0,0,0,0.35)' : '0 12px 30px rgba(17,19,21,0.08)',
        },
        components: {
          Layout: { siderBg: 'transparent', bodyBg: 'transparent', headerBg: 'transparent' },
          Menu: { itemBg: 'transparent', subMenuItemBg: 'transparent', itemSelectedBg: 'transparent' },
          Table: { headerBg: 'transparent' },
        },
      }}
    >
      <AntdApp>
        <Shell dark={dark} />
      </AntdApp>
    </ConfigProvider>
  );
}

function Shell({ dark }: { dark: boolean }) {
  const { message } = AntdApp.useApp();
  const [page, setPage] = useState<PageKey>('overview');
  const [dashboard, setDashboard] = useState<Dashboard | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selectedTid, setSelectedTid] = useState<number | null>(null);
  const [metric, setMetric] = useState<Metric>('views');
  const [granularity, setGranularity] = useState<Granularity>('day');
  const [history, setHistory] = useState<Snapshot[]>([]);
  const [periods, setPeriods] = useState<PeriodIncrement[]>([]);
  const [refreshTick, setRefreshTick] = useState(0);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [pollingAll, setPollingAll] = useState(false);
  const [drawerTid, setDrawerTid] = useState<number | null>(null);
  const [autoOpenAdd, setAutoOpenAdd] = useState(false);
  const refreshTimer = useRef<number | null>(null);

  const refreshDashboard = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const data = await api.getDashboard();
      setDashboard(data);
      setError(null);
      setLastUpdated(new Date());
      setRefreshTick((value) => value + 1);
      setSelectedTid((previous) => {
        if (previous !== null && data.views.some((view) => view.thread.id === previous)) return previous;
        return data.views[0]?.thread.id ?? null;
      });
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      if (!silent) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshDashboard();
    const off = api.onDataUpdated(() => {
      if (refreshTimer.current !== null) return;
      refreshTimer.current = window.setTimeout(() => {
        refreshTimer.current = null;
        void refreshDashboard(true);
      }, 400);
    });
    const interval = window.setInterval(() => {
      void refreshDashboard(true);
    }, 15000);
    return () => {
      off();
      window.clearInterval(interval);
      if (refreshTimer.current !== null) window.clearTimeout(refreshTimer.current);
    };
  }, [refreshDashboard]);

  useEffect(() => {
    if (selectedTid === null) {
      setHistory([]);
      return;
    }
    let cancelled = false;
    api
      .getHistory(selectedTid, 5000)
      .then((data) => {
        if (!cancelled) setHistory(data);
      })
      .catch(() => {
        if (!cancelled) setHistory([]);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedTid, refreshTick]);

  useEffect(() => {
    if (selectedTid === null) {
      setPeriods([]);
      return;
    }
    let cancelled = false;
    api
      .getIncrements(selectedTid, granularity)
      .then((data) => {
        if (!cancelled) setPeriods(data);
      })
      .catch(() => {
        if (!cancelled) setPeriods([]);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedTid, granularity, refreshTick]);

  const handlePollAll = async () => {
    if (pollingAll || !dashboard || dashboard.views.length === 0) return;
    setPollingAll(true);
    try {
      const summary = await api.pollAll();
      if (summary.failed > 0) {
        message.warning(`采集完成：成功 ${summary.succeeded} 个，失败 ${summary.failed} 个`);
      } else {
        message.success(`采集完成：${summary.succeeded} 个帖子已更新`);
      }
      await refreshDashboard(true);
    } catch (err) {
      message.error(errorMessage(err));
    } finally {
      setPollingAll(false);
    }
  };

  const handlePollThread = async (tid: number) => {
    try {
      await api.pollThread(tid);
      message.success(`帖子 ${tid} 采集完成`);
    } catch (err) {
      message.error(`帖子 ${tid} 采集失败：${errorMessage(err)}`);
    } finally {
      await refreshDashboard(true);
    }
  };

  const handleDeleteThread = async (tid: number) => {
    try {
      await api.removeThread(tid);
      message.success('帖子及全部历史已删除');
      if (drawerTid === tid) setDrawerTid(null);
      await refreshDashboard(true);
    } catch (err) {
      message.error(errorMessage(err));
    }
  };

  const handleQuit = async () => {
    try {
      await api.quitApp();
    } catch (err) {
      message.error(errorMessage(err));
    }
  };

  const menuItems = [
    { key: 'overview', icon: <DashboardOutlined />, label: '数据总览' },
    { key: 'threads', icon: <UnorderedListOutlined />, label: '帖子管理' },
    { key: 'settings', icon: <SettingOutlined />, label: '设置' },
  ];

  const apiStatus = dashboard?.api_running
    ? { dot: 'ok', text: 'API 已启用' }
    : dashboard?.settings.api_enabled
      ? { dot: 'warn', text: 'API 未启动' }
      : { dot: 'muted', text: 'API 未启用' };

  const views = dashboard?.views ?? [];

  return (
    <Layout className="app-layout">
      <Sider width={216} className="sidebar" theme="light">
        <div className="brand">
          <div className="brand-mark" aria-hidden="true">
            <span />
            <span />
            <span />
            <span />
          </div>
          <div>
            <div className="brand-name">KLPBBS Stats</div>
            <div className="brand-sub">苦力怕论坛 · 数据面板</div>
          </div>
        </div>

        <div className="nav-caption">工作区</div>
        <Menu
          mode="inline"
          theme="dark"
          selectedKeys={[page]}
          items={menuItems}
          onClick={({ key }) => setPage(key as PageKey)}
          className="side-menu"
        />

        <div className="sidebar-spacer" />

        <div className="sidebar-status">
          <div className="sidebar-status-head">
            <span className="status-dot ok" />
            自动轮询
          </div>
          <div className="sidebar-status-row">
            <span>跟踪帖子</span>
            <strong className="num">{views.length}</strong>
          </div>
          <div className="sidebar-status-row">
            <span>最近刷新</span>
            <strong className="num">
              {lastUpdated ? lastUpdated.toLocaleTimeString('zh-CN', { hour12: false }) : '—'}
            </strong>
          </div>
          <div className="sidebar-status-row">
            <span>版本</span>
            <strong className="num">1.1.0</strong>
          </div>
        </div>

        <Popconfirm
          title="退出程序？"
          description="退出后自动轮询和内置 API 都会停止；关闭主窗口只会缩到托盘继续运行。"
          okText="退出"
          cancelText="取消"
          okButtonProps={{ danger: true }}
          onConfirm={handleQuit}
        >
          <Button type="text" danger icon={<PoweroffOutlined />} className="quit-button" block>
            退出程序
          </Button>
        </Popconfirm>
      </Sider>

      <Layout className="main-layout">
        <header className="topbar">
          <div>
            <h1>{pageMeta[page].title}</h1>
            <p>{pageMeta[page].subtitle}</p>
          </div>
          <div className="topbar-actions">
            <Tooltip title="内置只读 HTTP API 状态；可在「设置」中修改">
              <span className="api-status">
                <ApiOutlined />
                <span className={`status-dot ${apiStatus.dot}`} />
                {apiStatus.text}
              </span>
            </Tooltip>
            <Button
              type={page === 'overview' ? 'primary' : 'default'}
              icon={<ReloadOutlined />}
              loading={pollingAll}
              disabled={views.length === 0}
              onClick={handlePollAll}
            >
              立即采集
            </Button>
          </div>
        </header>

        <Content className="content">
          <div className="content-inner">
            {error && dashboard && (
              <div className="inline-notice">
                <span>刷新失败：{error}</span>
                <Button type="link" size="small" onClick={() => refreshDashboard()}>
                  重试
                </Button>
              </div>
            )}

            {!dashboard && loading && (
              <div className="full-loading">
                <Spin size="large" />
                <span>正在读取本地数据…</span>
              </div>
            )}

            {!dashboard && !loading && (
              <div className="full-error">
                <div className="notice error">
                  <strong>无法启动桌面后端</strong>
                  <p>{error ?? '未知错误'}</p>
                </div>
                <Button type="primary" icon={<ReloadOutlined />} onClick={() => refreshDashboard()}>
                  重新加载
                </Button>
              </div>
            )}

            {dashboard && page === 'overview' && (
              <OverviewPage
                dashboard={dashboard}
                selectedTid={selectedTid}
                onSelectTid={setSelectedTid}
                metric={metric}
                onMetric={setMetric}
                granularity={granularity}
                onGranularity={setGranularity}
                history={history}
                periods={periods}
                dark={dark}
                onGoThreads={() => setPage('threads')}
                onOpenAdd={() => {
                  setPage('threads');
                  setAutoOpenAdd(true);
                }}
              />
            )}

            {dashboard && page === 'threads' && (
              <ThreadsPage
                views={views}
                loading={loading}
                onRefresh={() => refreshDashboard(true)}
                onOpenThread={(tid) => setDrawerTid(tid)}
                onPollThread={handlePollThread}
                onDeleteThread={handleDeleteThread}
                autoOpenAdd={autoOpenAdd}
                onAutoOpenHandled={() => setAutoOpenAdd(false)}
              />
            )}

            {dashboard && page === 'settings' && (
              <SettingsPage
                settings={dashboard.settings}
                apiRunning={dashboard.api_running}
                refreshTick={refreshTick}
                onSaved={async () => {
                  await refreshDashboard(true);
                }}
              />
            )}
          </div>
        </Content>
      </Layout>

      <ThreadDrawer
        tid={drawerTid}
        refreshTick={refreshTick}
        onClose={() => setDrawerTid(null)}
        onChanged={() => refreshDashboard(true)}
      />
    </Layout>
  );
}

export default Root;
