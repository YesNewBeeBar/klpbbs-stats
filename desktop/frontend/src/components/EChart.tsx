import { useEffect, useRef } from 'react';
import * as echarts from 'echarts';
import type { EChartsOption } from 'echarts';

interface Props {
  option: EChartsOption | null;
  height?: number;
  empty?: boolean;
  emptyText?: string;
}

export function EChart({ option, height = 320, empty = false, emptyText = '暂无数据' }: Props) {
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<echarts.ECharts | null>(null);

  useEffect(() => {
    if (empty || !option || !containerRef.current) {
      if (chartRef.current) {
        chartRef.current.dispose();
        chartRef.current = null;
      }
      return;
    }
    if (!chartRef.current) {
      chartRef.current = echarts.init(containerRef.current, undefined, { renderer: 'canvas' });
    }
    chartRef.current.setOption(option, { notMerge: true });
  }, [option, empty]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const observer = new ResizeObserver(() => {
      chartRef.current?.resize();
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useEffect(
    () => () => {
      chartRef.current?.dispose();
      chartRef.current = null;
    },
    [],
  );

  if (empty) {
    return (
      <div className="chart-empty" style={{ height }}>
        <div className="chart-empty-art" aria-hidden="true">
          <span />
          <span />
          <span />
          <span />
          <span />
        </div>
        <div>{emptyText}</div>
      </div>
    );
  }

  return <div ref={containerRef} className="echart" style={{ height }} />;
}
