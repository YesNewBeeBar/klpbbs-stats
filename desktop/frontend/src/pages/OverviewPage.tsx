import { useMemo } from 'react';
import { App as AntdApp, Button, Segmented, Select } from 'antd';
import {
  ArrowRightOutlined,
  DownloadOutlined,
  EyeOutlined,
  LineChartOutlined,
  MessageOutlined,
  PlusOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons';
import type { Dashboard, Granularity, Metric, PeriodIncrement, Snapshot, ThreadView } from '../types';
import { EChart } from '../components/EChart';
import {
  buildBarOption,
  buildLineOption,
  buildPieOption,
  formatDateTime,
  formatNumber,
  formatShortTime,
  metricMeta,
  periodMetric,
  snapshotMetric,
} from '../charts';
import { api } from '../api';
import { errorMessage, truncate } from '../utils';

interface Props {
  dashboard: Dashboard;
  selectedTid: number | null;
  onSelectTid: (tid: number) => void;
  metric: Metric;
  onMetric: (metric: Metric) => void;
  granularity: Granularity;
  onGranularity: (granularity: Granularity) => void;
  history: Snapshot[];
  periods: PeriodIncrement[];
  dark: boolean;
  onGoThreads: () => void;
  onOpenAdd: () => void;
}

const granularityLabels: Record<Granularity, string> = {
  poll: '每次抓取',
  day: '每日',
  week: '每周',
  month: '每月',
};

function sumLatest(views: ThreadView[], pick: (view: ThreadView) => number | null | undefined): number | null {
  let sum = 0;
  let found = false;
  for (const view of views) {
    const value = pick(view);
    if (value !== null && value !== undefined) {
      sum += value;
      found = true;
    }
  }
  return found ? sum : null;
}

function signedNumber(value: number | null | undefined): string {
  if (value === null || value === undefined) return '—';
  if (value > 0) return `+${formatNumber(value)}`;
  return formatNumber(value);
}

function deltaClass(value: number | null | undefined): string {
  if (value === null || value === undefined || value === 0) return 'delta-zero';
  return value > 0 ? 'delta-up' : 'delta-down';
}

function CompareItem({ label, value, tone }: { label: string; value: string; tone?: string }) {
  return (
    <div className="compare-item">
      <span>{label}</span>
      <strong className={`num ${tone ?? ''}`}>{value}</strong>
    </div>
  );
}

export function OverviewPage({
  dashboard,
  selectedTid,
  onSelectTid,
  metric,
  onMetric,
  granularity,
  onGranularity,
  history,
  periods,
  dark,
  onGoThreads,
  onOpenAdd,
}: Props) {
  const { message } = AntdApp.useApp();
  const views = dashboard.views;
  const selectedView = views.find((v) => v.thread.id === selectedTid) ?? views[0] ?? null;

  const lineOption = useMemo(() => buildLineOption(history, metric, dark), [history, metric, dark]);
  const barOption = useMemo(() => buildBarOption(periods, metric, dark), [periods, metric, dark]);
  const pieOption = useMemo(
    () => buildPieOption(selectedView?.latest_snapshot ?? null, dark),
    [selectedView?.latest_snapshot, dark],
  );

  const linePoints = useMemo(
    () =>
      history
        .map((snapshot) => ({ value: snapshotMetric(snapshot, metric), capturedAt: snapshot.captured_at }))
        .filter((point): point is { value: number; capturedAt: string } => point.value !== null),
    [history, metric],
  );
  const latestPoint = linePoints.at(-1);
  const previousPoint = linePoints.at(-2);
  const firstPoint = linePoints[0];
  const latestVsPrevious =
    latestPoint && previousPoint ? latestPoint.value - previousPoint.value : null;
  const rangeChange =
    latestPoint && firstPoint && linePoints.length > 1 ? latestPoint.value - firstPoint.value : null;

  const barPoints = useMemo(
    () =>
      periods
        .map((period) => ({ label: period.label, value: periodMetric(period, metric) }))
        .filter((point): point is { label: string; value: number } => point.value !== null),
    [periods, metric],
  );
  const latestPeriod = barPoints.at(-1);
  const maxPeriod = barPoints.reduce<{ label: string; value: number } | null>(
    (best, item) => (best === null || item.value > best.value ? item : best),
    null,
  );
  const averagePeriod = barPoints.length
    ? Math.round(barPoints.reduce((sum, item) => sum + item.value, 0) / barPoints.length)
    : null;

  const pieSlices = (selectedView?.latest_snapshot?.attachments ?? []).filter(
    (attachment) => attachment.downloads !== null && (attachment.downloads ?? 0) > 0,
  );
  const pieTotal = pieSlices.reduce((sum, attachment) => sum + (attachment.downloads ?? 0), 0);
  const pieTop = pieSlices.reduce<(typeof pieSlices)[number] | null>(
    (best, attachment) => (best === null || (attachment.downloads ?? 0) > (best.downloads ?? 0) ? attachment : best),
    null,
  );

  const exportChart = async (type: 'line' | 'bar' | 'pie', format: 'png' | 'svg') => {
    if (!selectedView) return;
    try {
      const path = await api.saveChart(
        selectedView.thread.id,
        type,
        granularity,
        type === 'pie' ? 'downloads' : metric,
        format,
        dark ? 'dark' : 'light',
      );
      if (path) message.success(`图表已导出到 ${path}`);
    } catch (error) {
      message.error(errorMessage(error));
    }
  };

  if (views.length === 0) {
    return (
      <div className="empty-card">
        <div className="empty-card-icon">
          <LineChartOutlined />
        </div>
        <h2>还没有跟踪的帖子</h2>
        <p>添加一个苦力怕论坛帖子链接，程序会立即采集一次，之后按设定的间隔自动更新。</p>
        <div className="empty-steps">
          <div className="empty-step">
            <span className="num">01</span>
            <strong>添加帖子链接</strong>
            <span>支持 thread 页面与 forum.php?tid= 链接</span>
          </div>
          <div className="empty-step">
            <span className="num">02</span>
            <strong>等待自动轮询</strong>
            <span>默认每 1 小时采集一次，可在设置中调整</span>
          </div>
          <div className="empty-step">
            <span className="num">03</span>
            <strong>查看累计与增量</strong>
            <span>对比最近两次采集，生成趋势、新增与附件分布</span>
          </div>
        </div>
        <div className="empty-actions">
          <Button type="primary" icon={<PlusOutlined />} onClick={onOpenAdd}>
            添加帖子
          </Button>
          <Button onClick={onGoThreads}>查看帖子管理</Button>
        </div>
        <div className="empty-foot">公开只读 API 默认关闭，可在「设置」中开启。</div>
      </div>
    );
  }

  const totalViews = sumLatest(views, (v) => v.latest_snapshot?.views);
  const totalReplies = sumLatest(views, (v) => v.latest_snapshot?.replies);
  const totalDownloads = sumLatest(views, (v) => v.latest_snapshot?.downloads_total);
  const deltaViews = sumLatest(views, (v) => v.latest_increment?.views_delta);
  const deltaReplies = sumLatest(views, (v) => v.latest_increment?.replies_delta);
  const deltaDownloads = sumLatest(views, (v) => v.latest_increment?.downloads_delta);
  const okCount = views.filter((v) => v.thread.status === 'ok').length;
  const partialCount = views.filter((v) => v.thread.status === 'partial').length;
  const errorCount = views.filter((v) => v.thread.status === 'error').length;
  const pendingCount = views.filter((v) => v.thread.status === 'pending').length;
  const latestSuccess = views
    .map((v) => v.thread.last_success_at)
    .filter((v): v is string => Boolean(v))
    .sort()
    .at(-1);
  const latestSuccessText = latestSuccess ? formatDateTime(latestSuccess) : '—';
  const statusSummary = [
    okCount > 0 ? `正常 ${okCount}` : '',
    partialCount > 0 ? `缺失 ${partialCount}` : '',
    errorCount > 0 ? `异常 ${errorCount}` : '',
    pendingCount > 0 ? `待采集 ${pendingCount}` : '',
  ]
    .filter(Boolean)
    .join(' · ');

  const pieTopShare = pieTop && pieTotal > 0 ? Math.round(((pieTop.downloads ?? 0) / pieTotal) * 100) : null;
  const latestSnapshot = selectedView?.latest_snapshot ?? null;
  const latestCapture = latestSnapshot ? formatDateTime(latestSnapshot.captured_at) : '—';

  return (
    <div className="page-stack">
      <div className="stat-grid">
        <div className="stat-card">
          <div className="stat-head">
            <span className="stat-label"><UnorderedListOutlined /> 跟踪帖子</span>
            <span className="stat-context">自动轮询</span>
          </div>
          <div className="stat-value num">{formatNumber(views.length)}</div>
          <div className="stat-foot">
            {statusSummary || '暂无采集结果'} · 最近 {latestSuccess ? formatShortTime(latestSuccess) : '—'}
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-head">
            <span className="stat-label"><EyeOutlined /> 浏览量</span>
            <span className="stat-context">最新累计</span>
          </div>
          <div className="stat-value num">{formatNumber(totalViews)}</div>
          <div className="stat-foot">
            <span className={deltaClass(deltaViews)}>本次 {signedNumber(deltaViews)}</span>
            <span className="foot-sep">·</span>
            <span>最近 {latestSuccessText}</span>
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-head">
            <span className="stat-label"><MessageOutlined /> 评论量</span>
            <span className="stat-context">最新累计</span>
          </div>
          <div className="stat-value num">{formatNumber(totalReplies)}</div>
          <div className="stat-foot">
            <span className={deltaClass(deltaReplies)}>本次 {signedNumber(deltaReplies)}</span>
            <span className="foot-sep">·</span>
            <span>最近 {latestSuccessText}</span>
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-head">
            <span className="stat-label"><DownloadOutlined /> 附件下载量</span>
            <span className="stat-context">最新累计</span>
          </div>
          <div className="stat-value num">{formatNumber(totalDownloads)}</div>
          <div className="stat-foot">
            <span className={deltaClass(deltaDownloads)}>本次 {signedNumber(deltaDownloads)}</span>
            <span className="foot-sep">·</span>
            <span>最近 {latestSuccessText}</span>
          </div>
        </div>
      </div>

      <div className="overview-controls">
        <div className="control-group control-group-grow">
          <span className="control-label">帖子</span>
          <Select
            className="thread-select"
            variant="borderless"
            value={selectedView?.thread.id}
            onChange={onSelectTid}
            options={views.map((v) => ({
              value: v.thread.id,
              label: `${v.thread.title || '尚未采集标题'} · ${v.thread.id}`,
            }))}
            showSearch
            optionFilterProp="label"
            popupMatchSelectWidth={false}
          />
        </div>
        <div className="control-group">
          <span className="control-label">指标</span>
          <Segmented
            value={metric}
            onChange={(value) => onMetric(value as Metric)}
            options={(Object.keys(metricMeta) as Metric[]).map((key) => ({
              value: key,
              label: metricMeta[key].label,
            }))}
          />
        </div>
        <div className="control-group">
          <span className="control-label">增量</span>
          <Segmented
            value={granularity}
            onChange={(value) => onGranularity(value as Granularity)}
            options={(Object.keys(granularityLabels) as Granularity[]).map((key) => ({
              value: key,
              label: granularityLabels[key],
            }))}
          />
        </div>
      </div>

      <div className="chart-grid">
        <section className="panel chart-card chart-card-wide">
          <header className="panel-head">
            <div>
              <h3>{metricMeta[metric].label}趋势</h3>
              <p>累计值 · {history.length} 条快照 · 最近采集 {latestCapture}</p>
            </div>
            <div className="panel-actions">
              <Button type="text" size="small" icon={<DownloadOutlined />} onClick={() => exportChart('line', 'png')} disabled={!lineOption}>
                PNG
              </Button>
              <Button type="text" size="small" onClick={() => exportChart('line', 'svg')} disabled={!lineOption}>
                SVG
              </Button>
            </div>
          </header>
          {linePoints.length > 0 && (
            <div className="chart-compare">
              <CompareItem label="当前" value={formatNumber(latestPoint?.value)} />
              <CompareItem label="上次" value={formatNumber(previousPoint?.value)} />
              <CompareItem label="本次变化" value={signedNumber(latestVsPrevious)} tone={deltaClass(latestVsPrevious)} />
              <CompareItem label="区间变化" value={signedNumber(rangeChange)} tone={deltaClass(rangeChange)} />
            </div>
          )}
          <EChart option={lineOption} height={320} empty={!lineOption} emptyText="还没有可绘制的历史快照" />
        </section>

        <section className="panel chart-card">
          <header className="panel-head">
            <div>
              <h3>{metricMeta[metric].label}新增</h3>
              <p>按{granularityLabels[granularity]}汇总 · {periods.length} 个周期</p>
            </div>
            <div className="panel-actions">
              <Button type="text" size="small" icon={<DownloadOutlined />} onClick={() => exportChart('bar', 'png')} disabled={!barOption}>
                PNG
              </Button>
              <Button type="text" size="small" onClick={() => exportChart('bar', 'svg')} disabled={!barOption}>
                SVG
              </Button>
            </div>
          </header>
          {barPoints.length > 0 && (
            <div className="chart-compare">
              <CompareItem label={`本${granularity === 'poll' ? '次' : '期'}`} value={signedNumber(latestPeriod?.value)} tone={deltaClass(latestPeriod?.value)} />
              <CompareItem label="区间最高" value={signedNumber(maxPeriod?.value)} />
              <CompareItem label="周期均值" value={signedNumber(averagePeriod)} />
            </div>
          )}
          <EChart option={barOption} height={300} empty={!barOption} emptyText="还没有可用的增量记录" />
        </section>

        <section className="panel chart-card">
          <header className="panel-head">
            <div>
              <h3>附件下载分布</h3>
              <p>最新快照 · {latestSnapshot?.attachments.length ?? 0} 个附件</p>
            </div>
            <div className="panel-actions">
              <Button type="text" size="small" icon={<DownloadOutlined />} onClick={() => exportChart('pie', 'png')} disabled={!pieOption}>
                PNG
              </Button>
              <Button type="text" size="small" onClick={() => exportChart('pie', 'svg')} disabled={!pieOption}>
                SVG
              </Button>
            </div>
          </header>
          {pieSlices.length > 0 && (
            <div className="chart-compare">
              <CompareItem label="下载合计" value={formatNumber(pieTotal)} />
              <CompareItem label="有下载附件" value={`${pieSlices.length} 个`} />
              <CompareItem
                label="最高占比"
                value={pieTopShare === null ? '—' : `${pieTopShare}% · ${truncate(pieTop?.filename || `附件 ${pieTop?.aid}`, 18)}`}
              />
            </div>
          )}
          <EChart option={pieOption} height={300} empty={!pieOption} emptyText="当前帖子没有显示下载次数大于 0 的附件" />
        </section>
      </div>

      <div className="footnote">
        <span>口径：首次采集只建立基线；缺失值不计入新增；计数回退会标记异常并重新建立基线。</span>
        <Button type="link" size="small" onClick={onGoThreads}>
          帖子管理 <ArrowRightOutlined />
        </Button>
      </div>
    </div>
  );
}
