import { useEffect, useState } from 'react';
import {
  App as AntdApp,
  Button,
  Input,
  Modal,
  Popconfirm,
  Space,
  Table,
  Tooltip,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  DeleteOutlined,
  EyeOutlined,
  InfoCircleOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import type { ThreadStatus, ThreadView } from '../types';
import { api } from '../api';
import { formatNumber, formatShortTime } from '../charts';
import { errorMessage, truncate } from '../utils';

interface Props {
  views: ThreadView[];
  loading: boolean;
  onRefresh: () => Promise<void> | void;
  onOpenThread: (tid: number) => void;
  onPollThread: (tid: number) => Promise<void>;
  onDeleteThread: (tid: number) => Promise<void>;
  autoOpenAdd: boolean;
  onAutoOpenHandled: () => void;
}

const statusMeta: Record<ThreadStatus, { dot: string; label: string }> = {
  ok: { dot: 'ok', label: '正常' },
  partial: { dot: 'warn', label: '部分缺失' },
  error: { dot: 'error', label: '异常' },
  pending: { dot: 'muted', label: '待采集' },
};

function intervalLabel(seconds: number): string {
  if (seconds % 86400 === 0) return `${seconds / 86400} 天`;
  if (seconds % 3600 === 0) return `${seconds / 3600} 小时`;
  if (seconds % 60 === 0) return `${seconds / 60} 分钟`;
  return `${seconds} 秒`;
}

function DeltaText({ value }: { value: number | null | undefined }) {
  if (value === null || value === undefined) return <span className="delta-zero">—</span>;
  if (value === 0) return <span className="delta-zero">0</span>;
  return <span className="delta-up">+{formatNumber(value)}</span>;
}

function StatusText({ status, error }: { status: ThreadStatus; error?: string }) {
  const meta = statusMeta[status] ?? statusMeta.pending;
  const label = (
    <span className={`status-text ${meta.dot}`}>
      <span className={`status-dot ${meta.dot}`} />
      {meta.label}
    </span>
  );
  if (status === 'error' && error) {
    return <Tooltip title={truncate(error, 140)}>{label}</Tooltip>;
  }
  return label;
}

export function ThreadsPage({
  views,
  loading,
  onRefresh,
  onOpenThread,
  onPollThread,
  onDeleteThread,
  autoOpenAdd,
  onAutoOpenHandled,
}: Props) {
  const { message } = AntdApp.useApp();
  const [addOpen, setAddOpen] = useState(false);
  const [addUrl, setAddUrl] = useState('');
  const [adding, setAdding] = useState(false);
  const [busyId, setBusyId] = useState<number | null>(null);

  useEffect(() => {
    if (autoOpenAdd) {
      setAddOpen(true);
      onAutoOpenHandled();
    }
  }, [autoOpenAdd, onAutoOpenHandled]);

  const handleAdd = async () => {
    const value = addUrl.trim();
    if (!value) {
      message.warning('请输入帖子链接');
      return;
    }
    setAdding(true);
    try {
      const result = await api.addThread(value);
      if (result.warning) {
        message.warning(result.warning, 6);
      } else {
        message.success('帖子已添加并完成首次采集');
      }
      setAddUrl('');
      setAddOpen(false);
      await onRefresh();
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setAdding(false);
    }
  };

  const handlePoll = async (tid: number) => {
    setBusyId(tid);
    try {
      await onPollThread(tid);
    } finally {
      setBusyId(null);
    }
  };

  const okCount = views.filter((view) => view.thread.status === 'ok').length;
  const partialCount = views.filter((view) => view.thread.status === 'partial').length;
  const errorCount = views.filter((view) => view.thread.status === 'error').length;
  const pendingCount = views.filter((view) => view.thread.status === 'pending').length;

  const columns: TableColumnsType<ThreadView> = [
    {
      title: '帖子',
      key: 'thread',
      width: 290,
      render: (_, record) => (
        <div className="thread-cell">
          <button type="button" className="thread-title-link" onClick={() => onOpenThread(record.thread.id)}>
            {record.thread.title || '尚未采集标题'}
          </button>
          <div className="cell-sub num">
            ID {record.thread.id} · 每 {intervalLabel(record.thread.interval_seconds)}采集
          </div>
        </div>
      ),
    },
    {
      title: '状态',
      key: 'status',
      width: 84,
      render: (_, record) => <StatusText status={record.thread.status} error={record.thread.last_error} />,
    },
    {
      title: '浏览量',
      key: 'views',
      width: 120,
      align: 'right',
      render: (_, record) => (
        <div className="metric-cell">
          <span className="metric-main num">{formatNumber(record.latest_snapshot?.views)}</span>
          <span className="metric-sub">本次 <DeltaText value={record.latest_increment?.views_delta} /></span>
        </div>
      ),
    },
    {
      title: '评论量',
      key: 'replies',
      width: 110,
      align: 'right',
      render: (_, record) => (
        <div className="metric-cell">
          <span className="metric-main num">{formatNumber(record.latest_snapshot?.replies)}</span>
          <span className="metric-sub">本次 <DeltaText value={record.latest_increment?.replies_delta} /></span>
        </div>
      ),
    },
    {
      title: '附件下载量',
      key: 'downloads',
      width: 135,
      align: 'right',
      render: (_, record) => (
        <div className="metric-cell">
          <span className="metric-main num">{formatNumber(record.latest_snapshot?.downloads_total)}</span>
          <span className="metric-sub">本次 <DeltaText value={record.latest_increment?.downloads_delta} /></span>
        </div>
      ),
    },
    {
      title: '采集时间',
      key: 'time',
      width: 155,
      render: (_, record) => (
        <div className="time-cell num">
          <span>{record.thread.last_success_at ? formatShortTime(record.thread.last_success_at) : '—'}</span>
          <span className="cell-sub">下次 {formatShortTime(record.thread.next_poll_at)}</span>
        </div>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 108,
      align: 'right',
      render: (_, record) => (
        <Space size={2}>
          <Tooltip title="查看详情">
            <Button type="text" size="small" icon={<EyeOutlined />} onClick={() => onOpenThread(record.thread.id)} />
          </Tooltip>
          <Tooltip title="立即采集">
            <Button
              type="text"
              size="small"
              icon={<ReloadOutlined spin={busyId === record.thread.id} />}
              loading={busyId === record.thread.id}
              onClick={() => handlePoll(record.thread.id)}
            />
          </Tooltip>
          <Popconfirm
            title="删除这个帖子？"
            description="全部快照、增量与附件统计会一并删除，无法恢复。"
            okText="删除"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            onConfirm={() => onDeleteThread(record.thread.id)}
          >
            <Tooltip title="删除帖子及历史">
              <Button type="text" size="small" danger icon={<DeleteOutlined />} />
            </Tooltip>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <div className="page-stack">
      <div className="section-bar">
        <div className="section-summary">
          <span><strong className="num">{views.length}</strong> 个帖子</span>
          <span className="summary-sep">·</span>
          <span className="muted">正常 {okCount} · 部分缺失 {partialCount} · 异常 {errorCount} · 待采集 {pendingCount}</span>
        </div>
        <Space size={8}>
          <Button icon={<ReloadOutlined />} onClick={() => onRefresh()} loading={loading}>
            刷新
          </Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => setAddOpen(true)}>
            添加帖子
          </Button>
        </Space>
      </div>

      <div className="panel table-panel">
        <Table<ThreadView>
          rowKey={(record) => record.thread.id}
          columns={columns}
          dataSource={views}
          loading={loading}
          pagination={false}
          scroll={{ x: 1002 }}
          locale={{ emptyText: '还没有跟踪的帖子。点击右上角「添加帖子」开始。' }}
        />
      </div>

      <div className="footnote">
        <span>只接受 klpbbs.com 公开帖子链接，不下载附件。添加后立即采集一次并建立基线，之后按每个帖子的间隔轮询。</span>
      </div>

      <Modal
        open={addOpen}
        title="添加帖子"
        okText="添加并立即采集"
        cancelText="取消"
        confirmLoading={adding}
        onOk={handleAdd}
        onCancel={() => {
          if (!adding) setAddOpen(false);
        }}
        destroyOnHidden
      >
        <div className="modal-body">
          <p className="modal-hint">
            粘贴苦力怕论坛帖子链接，支持 <code>thread-12345-1-1.html</code> 和{' '}
            <code>forum.php?mod=viewthread&amp;tid=12345</code>。
          </p>
          <Input
            size="large"
            prefix={<LinkOutlined />}
            placeholder="https://klpbbs.com/thread-12345-1-1.html"
            value={addUrl}
            onChange={(event) => setAddUrl(event.target.value)}
            onPressEnter={handleAdd}
            allowClear
            autoFocus
          />
          <div className="modal-note">
            <InfoCircleOutlined /> 首次采集只建立基线，新增量记为 0；如果首次采集失败，帖子会保留并标记为异常。
          </div>
        </div>
      </Modal>
    </div>
  );
}
