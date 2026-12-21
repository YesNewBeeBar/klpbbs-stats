import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  App as AntdApp,
  Button,
  Drawer,
  Empty,
  InputNumber,
  Modal,
  Space,
  Table,
  Tabs,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  ClockCircleOutlined,
  DownloadOutlined,
  ExclamationCircleOutlined,
  ExportOutlined,
  InfoCircleOutlined,
  LinkOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import type { Attachment, AttachmentDelta, Increment, Snapshot, ThreadDetail, ThreadStatus } from '../types';
import { api } from '../api';
import { formatDateTime, formatNumber } from '../charts';
import { errorMessage, truncate } from '../utils';

interface Props {
  tid: number | null;
  refreshTick: number;
  onClose: () => void;
  onChanged: () => Promise<void> | void;
}

const statusMeta: Record<ThreadStatus, { dot: string; label: string }> = {
  ok: { dot: 'ok', label: '正常' },
  partial: { dot: 'warn', label: '部分缺失' },
  error: { dot: 'error', label: '异常' },
  pending: { dot: 'muted', label: '待采集' },
};

function Delta({ value }: { value: number | null | undefined }) {
  if (value === null || value === undefined) return <span className="delta-zero">—</span>;
  if (value === 0) return <span className="delta-zero">0</span>;
  return <span className={value > 0 ? 'delta-up' : 'delta-down'}>{value > 0 ? '+' : ''}{formatNumber(value)}</span>;
}

function StatusText({ status }: { status: ThreadStatus }) {
  const meta = statusMeta[status] ?? statusMeta.pending;
  return (
    <span className={`status-text ${meta.dot}`}>
      <span className={`status-dot ${meta.dot}`} />
      {meta.label}
    </span>
  );
}

function intervalText(seconds: number): string {
  if (seconds % 86400 === 0) return `${seconds / 86400} 天`;
  if (seconds % 3600 === 0) return `${seconds / 3600} 小时`;
  if (seconds % 60 === 0) return `${seconds / 60} 分钟`;
  return `${seconds} 秒`;
}

export function ThreadDrawer({ tid, refreshTick, onClose, onChanged }: Props) {
  const { message } = AntdApp.useApp();
  const [detail, setDetail] = useState<ThreadDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [actionLoading, setActionLoading] = useState<string | null>(null);
  const [intervalOpen, setIntervalOpen] = useState(false);
  const [intervalSeconds, setIntervalSeconds] = useState<number>(3600);

  const loadDetail = useCallback(async () => {
    if (tid === null) return;
    setLoading(true);
    try {
      const data = await api.getThreadDetail(tid);
      setDetail(data);
      setIntervalSeconds(data.view.thread.interval_seconds);
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setLoading(false);
    }
  }, [tid, message]);

  useEffect(() => {
    if (tid !== null) {
      void loadDetail();
    } else {
      setDetail(null);
    }
  }, [tid, refreshTick, loadDetail]);

  const deltaByAid = useMemo(() => {
    const map = new Map<number, AttachmentDelta>();
    for (const item of detail?.view.latest_increment?.attachments ?? []) {
      map.set(item.aid, item);
    }
    return map;
  }, [detail?.view.latest_increment]);

  const handlePoll = async () => {
    if (tid === null) return;
    setActionLoading('poll');
    try {
      await api.pollThread(tid);
      message.success('采集完成');
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setActionLoading(null);
      await loadDetail();
      await onChanged();
    }
  };

  const handleExport = async (format: 'json' | 'csv') => {
    if (tid === null) return;
    setActionLoading(format);
    try {
      const path = await api.saveExport(tid, format);
      if (path) message.success(`已导出到 ${path}`);
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setActionLoading(null);
    }
  };

  const handleSaveInterval = async () => {
    if (tid === null) return;
    if (!intervalSeconds || intervalSeconds < 60 || intervalSeconds > 2592000) {
      message.warning('轮询间隔必须在 60 秒到 30 天之间');
      return;
    }
    setActionLoading('interval');
    try {
      await api.updateThreadInterval(tid, intervalSeconds);
      message.success(`轮询间隔已改为 ${intervalText(intervalSeconds)}`);
      setIntervalOpen(false);
      await loadDetail();
      await onChanged();
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setActionLoading(null);
    }
  };

  const latest = detail?.view.latest_snapshot ?? null;
  const latestInc = detail?.view.latest_increment ?? null;
  const thread = detail?.view.thread;

  const attachmentColumns: TableColumnsType<Attachment> = [
    {
      title: '附件 ID',
      dataIndex: 'aid',
      width: 100,
      className: 'num-cell',
      render: (aid: number) => <span className="num">#{aid}</span>,
    },
    {
      title: '文件名',
      dataIndex: 'filename',
      ellipsis: true,
      render: (filename: string) => <span title={filename}>{filename}</span>,
    },
    {
      title: '大小',
      dataIndex: 'size_text',
      width: 96,
      className: 'num-cell',
      render: (value?: string) => value || '—',
    },
    {
      title: '累计下载',
      dataIndex: 'downloads',
      width: 108,
      align: 'right',
      className: 'num-cell',
      render: (value: number | null) => formatNumber(value),
    },
    {
      title: '本次新增',
      key: 'delta',
      width: 96,
      align: 'right',
      className: 'num-cell',
      render: (_, record) => <Delta value={deltaByAid.get(record.aid)?.delta} />,
    },
    {
      title: '标记',
      key: 'flag',
      width: 102,
      render: (_, record) => {
        const item = deltaByAid.get(record.aid);
        if (!item) return '—';
        if (item.anomaly) return <span className="flag-text error">计数回退</span>;
        if (item.baseline) return <span className="flag-text">新基线</span>;
        return <span className="flag-text">连续观测</span>;
      },
    },
  ];

  const historyColumns: TableColumnsType<Snapshot> = [
    {
      title: '采集时间',
      dataIndex: 'captured_at',
      width: 170,
      className: 'num-cell',
      render: (value: string) => formatDateTime(value, true),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 104,
      render: (status: string) => (
        <span className={`status-text ${status === 'ok' ? 'ok' : 'warn'}`}>
          <span className={`status-dot ${status === 'ok' ? 'ok' : 'warn'}`} />
          {status === 'ok' ? '完整' : '部分缺失'}
        </span>
      ),
    },
    {
      title: '浏览量',
      dataIndex: 'views',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null) => formatNumber(value),
    },
    {
      title: '评论量',
      dataIndex: 'replies',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null) => formatNumber(value),
    },
    {
      title: '附件下载合计',
      dataIndex: 'downloads_total',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null) => formatNumber(value),
    },
    {
      title: '附件数',
      dataIndex: 'attachments',
      width: 74,
      align: 'right',
      className: 'num-cell',
      render: (items: Attachment[]) => items.length,
    },
  ];

  const incrementColumns: TableColumnsType<Increment> = [
    {
      title: '采集时间',
      dataIndex: 'captured_at',
      width: 170,
      className: 'num-cell',
      render: (value: string) => formatDateTime(value, true),
    },
    {
      title: '浏览新增',
      dataIndex: 'views_delta',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null, record) => (
        <span>
          <Delta value={value} />
          {record.views_anomaly && <span className="flag-text error inline-flag">回退</span>}
        </span>
      ),
    },
    {
      title: '回复新增',
      dataIndex: 'replies_delta',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null, record) => (
        <span>
          <Delta value={value} />
          {record.replies_anomaly && <span className="flag-text error inline-flag">回退</span>}
        </span>
      ),
    },
    {
      title: '下载新增',
      dataIndex: 'downloads_delta',
      align: 'right',
      className: 'num-cell',
      render: (value: number | null, record) => (
        <span>
          <Delta value={value} />
          {record.downloads_anomaly && <span className="flag-text error inline-flag">回退</span>}
        </span>
      ),
    },
  ];

  return (
    <>
      <Drawer
        open={tid !== null}
        onClose={onClose}
        width={900}
        title={
          <div className="drawer-title">
            <span>帖子详情</span>
            {thread && <span className="drawer-id num">#{thread.id}</span>}
          </div>
        }
        destroyOnHidden
        className="thread-drawer"
      >
        {loading && !detail ? (
          <div className="drawer-loading">正在读取帖子数据…</div>
        ) : detail && thread ? (
          <div className="drawer-body">
            <div className="drawer-hero">
              <div className="drawer-hero-main">
                <div className="drawer-title-row">
                  <h2>{thread.title || '尚未采集标题'}</h2>
                  <StatusText status={thread.status} />
                </div>
                <div className="drawer-meta num">
                  <span><ClockCircleOutlined /> 最近采集 {formatDateTime(thread.last_success_at, true)}</span>
                  <span>下次 {formatDateTime(thread.next_poll_at)}</span>
                  <span>每 {intervalText(thread.interval_seconds)}采集</span>
                </div>
                <a className="drawer-link" href={thread.url} target="_blank" rel="noreferrer">
                  <LinkOutlined /> {thread.url}
                </a>
              </div>
              <Space wrap className="drawer-actions">
                <Button
                  type="primary"
                  icon={<ReloadOutlined />}
                  loading={actionLoading === 'poll'}
                  onClick={handlePoll}
                >
                  立即采集
                </Button>
                <Button icon={<ClockCircleOutlined />} onClick={() => setIntervalOpen(true)}>
                  修改间隔
                </Button>
                <Button
                  icon={<ExportOutlined />}
                  loading={actionLoading === 'json'}
                  onClick={() => handleExport('json')}
                >
                  导出 JSON
                </Button>
                <Button
                  icon={<DownloadOutlined />}
                  loading={actionLoading === 'csv'}
                  onClick={() => handleExport('csv')}
                >
                  导出 CSV
                </Button>
              </Space>
            </div>

            {thread.last_error && (
              <div className="notice error">
                <ExclamationCircleOutlined />
                <div>
                  <strong>最近一次采集异常</strong>
                  <p>{truncate(thread.last_error, 500)}</p>
                </div>
              </div>
            )}

            {latest && latest.warnings && latest.warnings.length > 0 && (
              <div className="notice warn">
                <InfoCircleOutlined />
                <div>
                  <strong>最新快照存在缺失</strong>
                  <p>{latest.warnings.join('；')}</p>
                </div>
              </div>
            )}

            <div className="detail-metrics">
              <div className="detail-metric">
                <span className="detail-metric-label">浏览量</span>
                <span className="detail-metric-value num">{formatNumber(latest?.views)}</span>
                <span className="detail-metric-delta">本次新增 <Delta value={latestInc?.views_delta} /></span>
              </div>
              <div className="detail-metric">
                <span className="detail-metric-label">评论量</span>
                <span className="detail-metric-value num">{formatNumber(latest?.replies)}</span>
                <span className="detail-metric-delta">本次新增 <Delta value={latestInc?.replies_delta} /></span>
              </div>
              <div className="detail-metric">
                <span className="detail-metric-label">附件下载合计</span>
                <span className="detail-metric-value num">{formatNumber(latest?.downloads_total)}</span>
                <span className="detail-metric-delta">本次新增 <Delta value={latestInc?.downloads_delta} /></span>
              </div>
            </div>

            <Tabs
              defaultActiveKey="attachments"
              className="detail-tabs"
              items={[
                {
                  key: 'attachments',
                  label: `附件明细 ${latest?.attachments.length ?? 0}`,
                  children: (
                    <Table<Attachment>
                      rowKey={(record) => record.aid}
                      size="small"
                      columns={attachmentColumns}
                      dataSource={latest?.attachments ?? []}
                      pagination={false}
                      scroll={{ x: 760 }}
                      locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="这个帖子没有可下载附件" /> }}
                    />
                  ),
                },
                {
                  key: 'history',
                  label: `历史快照 ${detail.history.length}`,
                  children: (
                    <Table<Snapshot>
                      rowKey={(record) => record.id}
                      size="small"
                      columns={historyColumns}
                      dataSource={[...detail.history].reverse()}
                      pagination={{ pageSize: 8, size: 'small', showSizeChanger: false }}
                      scroll={{ x: 760 }}
                      locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有历史快照" /> }}
                    />
                  ),
                },
                {
                  key: 'increments',
                  label: `增量记录 ${detail.increments.length}`,
                  children: (
                    <Table<Increment>
                      rowKey={(record) => record.snapshot_id}
                      size="small"
                      columns={incrementColumns}
                      dataSource={[...detail.increments].reverse()}
                      pagination={{ pageSize: 8, size: 'small', showSizeChanger: false }}
                      scroll={{ x: 620 }}
                      locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有增量记录" /> }}
                    />
                  ),
                },
              ]}
            />
          </div>
        ) : (
          <Empty description="没有找到这个帖子" />
        )}
      </Drawer>

      <Modal
        open={intervalOpen}
        title="修改轮询间隔"
        okText="保存"
        cancelText="取消"
        confirmLoading={actionLoading === 'interval'}
        onOk={handleSaveInterval}
        onCancel={() => setIntervalOpen(false)}
      >
        <div className="modal-body">
          <p className="modal-hint">仅影响当前帖子；下次采集时间按新间隔顺延。</p>
          <Space wrap>
            {[
              ['15 分钟', 900],
              ['30 分钟', 1800],
              ['1 小时', 3600],
              ['2 小时', 7200],
              ['6 小时', 21600],
              ['12 小时', 43200],
              ['24 小时', 86400],
            ].map(([label, value]) => (
              <Button
                key={value}
                size="small"
                type={intervalSeconds === value ? 'primary' : 'default'}
                onClick={() => setIntervalSeconds(value as number)}
              >
                {label}
              </Button>
            ))}
          </Space>
          <div className="interval-input-row">
            <InputNumber
              min={60}
              max={2592000}
              step={60}
              value={intervalSeconds}
              onChange={(value) => setIntervalSeconds(Number(value ?? 60))}
              style={{ width: 200 }}
              addonAfter="秒"
            />
            <span className="cell-sub num">当前 {intervalText(intervalSeconds)} · 允许 60 秒至 30 天</span>
          </div>
        </div>
      </Modal>
    </>
  );
}
