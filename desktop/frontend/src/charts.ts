import type { EChartsOption } from 'echarts';
import type { Metric, PeriodIncrement, Snapshot } from './types';

const MONO_FONT = '"JetBrains Mono", "Cascadia Mono", "SFMono-Regular", Consolas, "Liberation Mono", monospace';

export const metricMeta: Record<Metric, { label: string; short: string }> = {
  views: { label: '浏览量', short: '浏览' },
  replies: { label: '回复量', short: '回复' },
  downloads: { label: '附件下载量', short: '下载' },
};

const numberFormatter = new Intl.NumberFormat('zh-CN');

export function formatNumber(value: number | null | undefined): string {
  if (value === null || value === undefined) return '—';
  return numberFormatter.format(value);
}

export function formatCompact(value: number | null | undefined): string {
  if (value === null || value === undefined) return '—';
  const abs = Math.abs(value);
  if (abs >= 100_000_000) return `${(value / 100_000_000).toFixed(abs >= 1_000_000_000 ? 1 : 2)} 亿`;
  if (abs >= 10_000) return `${(value / 10_000).toFixed(abs >= 1_000_000 ? 1 : 2)} 万`;
  return numberFormatter.format(value);
}

export function formatDateTime(value?: string | null, withSeconds = false): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '—';
  const pad = (n: number) => String(n).padStart(2, '0');
  const base = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return withSeconds ? `${base}:${pad(d.getSeconds())}` : base;
}

export function formatShortTime(value: string): string {
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function snapshotMetric(snapshot: Snapshot, metric: Metric): number | null {
  if (metric === 'views') return snapshot.views;
  if (metric === 'replies') return snapshot.replies;
  return snapshot.downloads_total;
}

export function periodMetric(period: PeriodIncrement, metric: Metric): number | null {
  if (metric === 'views') return period.views_delta;
  if (metric === 'replies') return period.replies_delta;
  return period.downloads_delta;
}

function palette(dark: boolean) {
  return {
    text: dark ? '#b7bdc5' : '#3f454d',
    muted: dark ? '#7f8790' : '#858c95',
    series: dark ? '#d9dde2' : '#1d2329',
    surface: dark ? '#121518' : '#ffffff',
    split: dark ? 'rgba(255,255,255,0.055)' : 'rgba(17,19,21,0.06)',
    axis: dark ? 'rgba(255,255,255,0.08)' : 'rgba(17,19,21,0.08)',
    tooltipBg: dark ? '#171b1f' : '#ffffff',
    tooltipBorder: dark ? 'rgba(255,255,255,0.10)' : 'rgba(17,19,21,0.08)',
    tooltipText: dark ? '#f0f2f4' : '#111315',
  };
}

function monoAxisLabel(color: string) {
  return {
    color,
    fontSize: 10,
    fontFamily: MONO_FONT,
    hideOverlap: true,
  };
}

export function buildLineOption(history: Snapshot[], metric: Metric, dark: boolean): EChartsOption | null {
  const points = history
    .map((s) => [s.captured_at, snapshotMetric(s, metric)] as [string, number | null])
    .filter((p) => p[1] !== null);
  if (points.length === 0) return null;
  const c = palette(dark);
  const values = points.map((p) => p[1] as number);
  const min = Math.min(...values);
  const max = Math.max(...values);
  const padding = Math.max(1, Math.ceil((max - min) * 0.08));
  return {
    animationDuration: 300,
    textStyle: { fontFamily: 'Inter, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif' },
    grid: { left: 4, right: 20, top: 22, bottom: 8, containLabel: true },
    tooltip: {
      trigger: 'axis',
      backgroundColor: c.tooltipBg,
      borderColor: c.tooltipBorder,
      borderWidth: 1,
      padding: [8, 10],
      textStyle: { color: c.tooltipText, fontSize: 12 },
      axisPointer: { type: 'line', lineStyle: { color: c.axis, width: 1 } },
      valueFormatter: (value) => formatNumber(Number(value)),
    },
    xAxis: {
      type: 'time',
      axisLine: { lineStyle: { color: c.axis } },
      axisTick: { show: false },
      axisLabel: monoAxisLabel(c.muted),
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      min: Math.max(0, min - padding),
      max: max + padding,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { ...monoAxisLabel(c.muted), formatter: (value: number) => formatNumber(Math.round(value)) },
      splitLine: { lineStyle: { color: c.split, width: 1 } },
    },
    series: [
      {
        type: 'line',
        name: metricMeta[metric].label,
        data: points,
        showSymbol: points.length <= 48,
        symbol: 'circle',
        symbolSize: 5,
        smooth: false,
        connectNulls: false,
        lineStyle: { color: c.series, width: 1.8 },
        itemStyle: { color: c.series, borderColor: c.surface, borderWidth: 1.5 },
      },
    ],
  };
}

export function buildBarOption(periods: PeriodIncrement[], metric: Metric, dark: boolean): EChartsOption | null {
  const valid = periods.filter((p) => periodMetric(p, metric) !== null);
  if (valid.length === 0) return null;
  const c = palette(dark);
  return {
    animationDuration: 300,
    textStyle: { fontFamily: 'Inter, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif' },
    grid: { left: 4, right: 20, top: 22, bottom: 8, containLabel: true },
    tooltip: {
      trigger: 'axis',
      backgroundColor: c.tooltipBg,
      borderColor: c.tooltipBorder,
      borderWidth: 1,
      padding: [8, 10],
      textStyle: { color: c.tooltipText, fontSize: 12 },
      axisPointer: { type: 'shadow', shadowStyle: { color: dark ? 'rgba(255,255,255,0.04)' : 'rgba(17,19,21,0.04)' } },
      valueFormatter: (value) => formatNumber(Number(value)),
    },
    xAxis: {
      type: 'category',
      data: valid.map((p) => p.label),
      axisLine: { lineStyle: { color: c.axis } },
      axisTick: { show: false },
      axisLabel: monoAxisLabel(c.muted),
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { ...monoAxisLabel(c.muted), formatter: (value: number) => formatNumber(Math.round(value)) },
      splitLine: { lineStyle: { color: c.split, width: 1 } },
    },
    series: [
      {
        type: 'bar',
        name: `${metricMeta[metric].label}新增`,
        data: valid.map((p) => periodMetric(p, metric)),
        barMaxWidth: 28,
        itemStyle: { color: c.series, borderRadius: [3, 3, 0, 0] },
      },
    ],
  };
}

export function buildPieOption(latest: Snapshot | null, dark: boolean): EChartsOption | null {
  if (!latest) return null;
  const slices = latest.attachments
    .filter((a) => a.downloads !== null && (a.downloads ?? 0) > 0)
    .map((a) => ({
      name: a.filename || `附件 ${a.aid}`,
      value: a.downloads as number,
    }));
  if (slices.length === 0) return null;
  const c = palette(dark);
  const shades = dark
    ? ['#e5e7eb', '#b6bdc6', '#8b949e', '#6b7480', '#525b66', '#414952', '#333b44', '#2a3139']
    : ['#111315', '#4b5563', '#7b8490', '#a8b0b9', '#cbd1d8', '#dde1e6', '#e8ebef', '#f0f2f4'];
  return {
    color: shades,
    animationDuration: 300,
    textStyle: { fontFamily: 'Inter, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif' },
    tooltip: {
      trigger: 'item',
      backgroundColor: c.tooltipBg,
      borderColor: c.tooltipBorder,
      borderWidth: 1,
      padding: [8, 10],
      textStyle: { color: c.tooltipText, fontSize: 12 },
      formatter: (params: unknown) => {
        const p = params as { name: string; value: number; percent: number };
        return `${p.name}<br/>下载 ${formatNumber(p.value)} 次（${p.percent}%）`;
      },
    },
    legend: {
      type: 'scroll',
      orient: 'horizontal',
      bottom: 0,
      icon: 'circle',
      itemWidth: 7,
      itemHeight: 7,
      itemGap: 14,
      textStyle: { color: c.text, fontSize: 11 },
      pageTextStyle: { color: c.muted },
      pageIconColor: c.muted,
      pageIconInactiveColor: c.axis,
    },
    series: [
      {
        type: 'pie',
        radius: ['48%', '72%'],
        center: ['50%', '45%'],
        avoidLabelOverlap: true,
        itemStyle: {
          borderColor: c.surface,
          borderWidth: 2,
          borderRadius: 2,
        },
        label: {
          show: true,
          color: c.text,
          fontSize: 11,
          formatter: '{d}%',
        },
        labelLine: { length: 8, length2: 6, lineStyle: { color: c.axis } },
        emphasis: { scaleSize: 3 },
        data: slices,
      },
    ],
  };
}
