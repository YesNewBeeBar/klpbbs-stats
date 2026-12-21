import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  App as AntdApp,
  Button,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  ApiOutlined,
  ClockCircleOutlined,
  CopyOutlined,
  DeleteOutlined,
  DesktopOutlined,
  KeyOutlined,
  PlusOutlined,
  SaveOutlined,
} from '@ant-design/icons';
import type { Settings, Token, TokenCreated } from '../types';
import { api } from '../api';
import { formatDateTime } from '../charts';
import { errorMessage } from '../utils';

interface Props {
  settings: Settings;
  apiRunning: boolean;
  refreshTick: number;
  onSaved: (settings: Settings) => Promise<void> | void;
}

const timezoneOptions = [
  { value: 'Asia/Shanghai', label: 'Asia/Shanghai（北京时间）' },
  { value: 'UTC', label: 'UTC（协调世界时）' },
  { value: 'Asia/Tokyo', label: 'Asia/Tokyo（东京）' },
  { value: 'Asia/Singapore', label: 'Asia/Singapore（新加坡）' },
  { value: 'Europe/London', label: 'Europe/London（伦敦）' },
  { value: 'America/New_York', label: 'America/New_York（纽约）' },
];

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(textarea);
    return ok;
  }
}

export function SettingsPage({ settings, apiRunning, refreshTick, onSaved }: Props) {
  const { message } = AntdApp.useApp();
  const [draft, setDraft] = useState<Settings>(settings);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [tokens, setTokens] = useState<Token[]>([]);
  const [tokensLoading, setTokensLoading] = useState(false);
  const [tokenName, setTokenName] = useState('');
  const [creatingToken, setCreatingToken] = useState(false);
  const [createdToken, setCreatedToken] = useState<TokenCreated | null>(null);
  const [tokenModalOpen, setTokenModalOpen] = useState(false);

  useEffect(() => {
    if (!dirty) setDraft(settings);
  }, [settings, dirty]);

  const loadTokens = useCallback(async () => {
    setTokensLoading(true);
    try {
      setTokens(await api.listTokens());
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setTokensLoading(false);
    }
  }, [message]);

  useEffect(() => {
    void loadTokens();
  }, [loadTokens, refreshTick]);

  const update = <K extends keyof Settings>(key: K, value: Settings[K]) => {
    setDraft((prev) => ({ ...prev, [key]: value }));
    setDirty(true);
  };

  const handleSave = async () => {
    if (draft.default_interval_seconds < 60 || draft.default_interval_seconds > 2592000) {
      message.warning('默认轮询间隔必须在 60 秒到 30 天之间');
      return;
    }
    setSaving(true);
    try {
      const saved = await api.saveSettings(draft);
      setDraft(saved);
      setDirty(false);
      message.success('设置已保存');
      await onSaved(saved);
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setSaving(false);
    }
  };

  const handleCreateToken = async () => {
    const name = tokenName.trim();
    if (!name) {
      message.warning('请先填写 Key 名称');
      return;
    }
    setCreatingToken(true);
    try {
      const created = await api.createToken(name);
      setCreatedToken(created);
      setTokenName('');
      setTokenModalOpen(true);
      await loadTokens();
    } catch (error) {
      message.error(errorMessage(error));
    } finally {
      setCreatingToken(false);
    }
  };

  const handleRevoke = async (id: number) => {
    try {
      await api.revokeToken(id);
      message.success('Key 已吊销');
      await loadTokens();
    } catch (error) {
      message.error(errorMessage(error));
    }
  };

  const handleCopyToken = async () => {
    if (!createdToken) return;
    if (await copyText(createdToken.token)) message.success('已复制到剪贴板');
    else message.error('复制失败，请手动选择文本复制');
  };

  const timezoneOptionsWithCurrent = useMemo(() => {
    if (timezoneOptions.some((item) => item.value === draft.timezone)) return timezoneOptions;
    return [...timezoneOptions, { value: draft.timezone, label: draft.timezone }];
  }, [draft.timezone]);

  const tokenColumns: TableColumnsType<Token> = [
    { title: 'ID', dataIndex: 'id', width: 64, className: 'num-cell' },
    { title: '名称', dataIndex: 'name', width: 150, ellipsis: true },
    { title: '前缀', dataIndex: 'prefix', width: 130, render: (value: string) => <span className="num">{value}…</span> },
    { title: '创建时间', dataIndex: 'created_at', width: 160, className: 'num-cell', render: (value: string) => formatDateTime(value) },
    {
      title: '最近使用',
      dataIndex: 'last_used_at',
      width: 160,
      className: 'num-cell',
      render: (value?: string) => formatDateTime(value),
    },
    {
      title: '状态',
      key: 'status',
      width: 96,
      render: (_, record) =>
        record.revoked_at ? (
          <span className="status-text muted"><span className="status-dot muted" />已吊销</span>
        ) : (
          <span className="status-text ok"><span className="status-dot ok" />有效</span>
        ),
    },
    {
      title: '操作',
      key: 'action',
      width: 84,
      align: 'right',
      render: (_, record) =>
        record.revoked_at ? (
          <span className="cell-sub">—</span>
        ) : (
          <Popconfirm
            title="吊销这个 Key？"
            description="使用它的程序会立即失去访问权限，且无法恢复。"
            okText="吊销"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            onConfirm={() => handleRevoke(record.id)}
          >
            <Button type="text" size="small" danger icon={<DeleteOutlined />}>
              吊销
            </Button>
          </Popconfirm>
        ),
    },
  ];

  const apiBase = `http://${draft.api_listen || '127.0.0.1:8787'}`;
  const apiState = apiRunning
    ? { dot: 'ok', text: '运行中' }
    : draft.api_enabled
      ? { dot: 'warn', text: '已配置，尚未运行' }
      : { dot: 'muted', text: '未启用' };

  return (
    <div className="page-stack">
      <div className="section-bar">
        <div className="section-summary">
          <span className="muted">{dirty ? '有未保存的更改' : '所有更改已保存'}</span>
        </div>
        <Button type="primary" icon={<SaveOutlined />} loading={saving} disabled={!dirty} onClick={handleSave}>
          保存设置
        </Button>
      </div>

      <div className="settings-grid">
        <section className="panel settings-panel">
          <header className="panel-head">
            <div>
              <h3><ClockCircleOutlined /> 采集与时间</h3>
              <p>新添加帖子的默认轮询间隔，以及增量周期的切分时区。</p>
            </div>
          </header>
          <div className="setting-row">
            <div>
              <div className="setting-label">新帖默认轮询间隔</div>
              <div className="setting-hint">默认 3600 秒（1 小时），允许 60 秒至 30 天。</div>
            </div>
            <InputNumber
              className="num"
              min={60}
              max={2592000}
              step={60}
              value={draft.default_interval_seconds}
              onChange={(value) => update('default_interval_seconds', Number(value ?? 3600))}
              addonAfter="秒"
              style={{ width: 188 }}
            />
          </div>
          <div className="setting-row">
            <div>
              <div className="setting-label">统计时区</div>
              <div className="setting-hint">每日、每周、每月按此时区切分，周一为一周开始。</div>
            </div>
            <Select
              value={draft.timezone}
              onChange={(value) => update('timezone', value)}
              options={timezoneOptionsWithCurrent}
              style={{ width: 264 }}
            />
          </div>
        </section>

        <section className="panel settings-panel">
          <header className="panel-head">
            <div>
              <h3><DesktopOutlined /> Windows 后台</h3>
              <p>关闭主窗口时缩到托盘并继续轮询；明确退出才停止。</p>
            </div>
          </header>
          <div className="setting-row">
            <div>
              <div className="setting-label">开机自动启动</div>
              <div className="setting-hint">默认关闭。开启后登录 Windows 时自动启动程序。</div>
            </div>
            <Switch checked={draft.auto_start} onChange={(checked) => update('auto_start', checked)} />
          </div>
          <div className="setting-row">
            <div>
              <div className="setting-label">系统托盘</div>
              <div className="setting-hint">托盘菜单可显示主窗口、立即采集全部或退出程序。</div>
            </div>
            <span className="status-text ok"><span className="status-dot ok" />已启用</span>
          </div>
          <div className="setting-row">
            <div>
              <div className="setting-label">异常提醒方式</div>
              <div className="setting-hint">不弹出系统通知；采集异常显示在总览、帖子状态和托盘中。</div>
            </div>
            <span className="status-text muted"><span className="status-dot muted" />不弹窗</span>
          </div>
        </section>
      </div>

      <section className="panel settings-panel">
        <header className="panel-head">
          <div>
            <h3><ApiOutlined /> HTTP 只读 API</h3>
            <p>供网站或其他程序取数；不提供任何写接口，任务管理只在本机 GUI / CLI 完成。</p>
          </div>
          <span className="api-status">
            <span className={`status-dot ${apiState.dot}`} />
            {apiState.text}
          </span>
        </header>

        <div className="setting-row">
          <div>
            <div className="setting-label">启用内置只读 API</div>
            <div className="setting-hint">关闭时无法通过 HTTP 取数；Windows 默认关闭，需要手动开启。</div>
          </div>
          <Switch checked={draft.api_enabled} onChange={(checked) => update('api_enabled', checked)} />
        </div>
        <div className="setting-row">
          <div>
            <div className="setting-label">公开只读模式</div>
            <div className="setting-hint">开启后无需 Key 即可读取所有已跟踪帖子的公开统计；CORS 允许任意来源，不做 IP 白名单。</div>
          </div>
          <Switch checked={draft.api_public_read} onChange={(checked) => update('api_public_read', checked)} />
        </div>
        <div className="setting-row">
          <div>
            <div className="setting-label">监听地址</div>
            <div className="setting-hint">默认 127.0.0.1:8787。远程访问建议由 Nginx 反向代理，程序只监听本机。</div>
          </div>
          <Input
            className="num"
            value={draft.api_listen}
            onChange={(event) => update('api_listen', event.target.value)}
            placeholder="127.0.0.1:8787"
            style={{ width: 240 }}
          />
        </div>
        <div className="setting-row">
          <div>
            <div className="setting-label">每分钟请求上限</div>
            <div className="setting-hint">按 IP 计数，只用于防刷，不决定访问权限；换 IP 不会失去权限。0 表示关闭限流。</div>
          </div>
          <InputNumber
            className="num"
            min={0}
            max={100000}
            value={draft.api_rate_limit_per_minute}
            onChange={(value) => update('api_rate_limit_per_minute', Number(value ?? 0))}
            style={{ width: 160 }}
          />
        </div>
        <div className="setting-row">
          <div>
            <div className="setting-label">允许的 CORS 来源</div>
            <div className="setting-hint">* 表示任意来源；也可以填逗号分隔的来源列表。</div>
          </div>
          <Input
            value={draft.api_allow_origins}
            onChange={(event) => update('api_allow_origins', event.target.value)}
            placeholder="*"
            style={{ width: 300 }}
          />
        </div>

        <div className="api-reference">
          <div className="api-reference-title">调用地址</div>
          <div className="api-reference-grid">
            <div><span>帖子列表</span><code>{apiBase}/api/v1/threads</code></div>
            <div><span>单个帖子</span><code>{apiBase}/api/v1/threads/&#123;ID&#125;</code></div>
            <div><span>增量</span><code>{apiBase}/api/v1/threads/&#123;ID&#125;/increments?granularity=day</code></div>
            <div><span>OpenAPI</span><code>{apiBase}/api/v1/openapi.json</code></div>
          </div>
          <p className="api-reference-note">
            公开只读模式无需请求头；关闭后需要 <code>Authorization: Bearer &lt;只读 Key&gt;</code>。
          </p>
        </div>
      </section>

      <section className="panel settings-panel">
        <header className="panel-head">
          <div>
            <h3><KeyOutlined /> 只读访问 Key</h3>
            <p>公开只读模式关闭时使用。Key 不绑定 IP，可创建多个、可单独吊销；原始 Key 只在创建时显示一次。</p>
          </div>
        </header>
        <div className="token-create-row">
          <Input
            prefix={<KeyOutlined />}
            placeholder="Key 名称，例如 website"
            value={tokenName}
            onChange={(event) => setTokenName(event.target.value)}
            onPressEnter={handleCreateToken}
            style={{ maxWidth: 300 }}
            allowClear
          />
          <Button type="primary" icon={<PlusOutlined />} loading={creatingToken} onClick={handleCreateToken}>
            创建只读 Key
          </Button>
        </div>
        <Table<Token>
          rowKey={(record) => record.id}
          size="small"
          columns={tokenColumns}
          dataSource={tokens}
          loading={tokensLoading}
          pagination={false}
          scroll={{ x: 780 }}
          locale={{ emptyText: '还没有只读 Key。公开只读模式下无需创建。' }}
        />
      </section>

      <div className="footnote settings-footer">
        <span>{dirty ? '有未保存的更改' : '所有更改已保存'}</span>
        <Button type="primary" icon={<SaveOutlined />} loading={saving} disabled={!dirty} onClick={handleSave}>
          保存设置
        </Button>
      </div>

      <Modal
        open={tokenModalOpen}
        title="只读 Key 已创建"
        onCancel={() => {
          setTokenModalOpen(false);
          setCreatedToken(null);
        }}
        footer={[
          <Button key="copy" type="primary" icon={<CopyOutlined />} onClick={handleCopyToken}>
            复制 Key
          </Button>,
          <Button
            key="close"
            onClick={() => {
              setTokenModalOpen(false);
              setCreatedToken(null);
            }}
          >
            我已保存，关闭
          </Button>,
        ]}
      >
        <div className="modal-body">
          <div className="notice warn">
            <span className="status-dot warn" />
            <div>
              <strong>原始 Key 只显示这一次</strong>
              <p>关闭窗口后无法再次查看，只能重新创建。请保存到网站后端或密钥管理器中。</p>
            </div>
          </div>
          {createdToken && (
            <>
              <div className="token-box">
                <code>{createdToken.token}</code>
              </div>
              <div className="modal-note num">
                名称 {createdToken.info.name} · 前缀 {createdToken.info.prefix}…
              </div>
            </>
          )}
        </div>
      </Modal>
    </div>
  );
}
