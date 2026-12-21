// 可直接改这里，也可以用 ?api=https://your-api-host 覆盖。
const DEFAULT_API_BASE = 'http://127.0.0.1:8787';

const $ = (id) => document.getElementById(id);
const numberFormatter = new Intl.NumberFormat('zh-CN');

const state = {
  apiBase: '',
  threads: [],
  selectedTid: null,
};

function apiBaseFromLocation() {
  const fromQuery = new URLSearchParams(window.location.search).get('api');
  const configured = window.KLPBBS_API_BASE || fromQuery || DEFAULT_API_BASE;
  return configured.replace(/\/+$/, '');
}

function formatNumber(value) {
  return value === null || value === undefined ? '—' : numberFormatter.format(value);
}

function formatDelta(value) {
  if (value === null || value === undefined) return '本次新增 —';
  return `本次新增 +${numberFormatter.format(value)}`;
}

function formatTime(value) {
  if (!value) return '尚未成功采集';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return `最近采集 ${d.toLocaleString('zh-CN', { hour12: false })}`;
}

function setStatus(text, isError = false) {
  const el = $('status');
  el.textContent = text;
  el.classList.toggle('error', isError);
}

async function fetchJSON(path) {
  const response = await fetch(`${state.apiBase}${path}`, { headers: { Accept: 'application/json' } });
  if (!response.ok) {
    let detail = `HTTP ${response.status}`;
    try {
      const body = await response.json();
      detail = body?.error?.message || detail;
    } catch {
      // 保留 HTTP 状态作为提示
    }
    throw new Error(detail);
  }
  return response.json();
}

function chartURL(tid, params) {
  const theme = window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  const query = new URLSearchParams({ theme, ...params });
  return `${state.apiBase}/api/v1/threads/${tid}/chart?${query.toString()}`;
}

function renderThreadOptions() {
  const select = $('threadSelect');
  select.innerHTML = '';
  for (const view of state.threads) {
    const option = document.createElement('option');
    option.value = String(view.thread.id);
    option.textContent = `${view.thread.title || '尚未采集标题'} · ${view.thread.id}`;
    select.appendChild(option);
  }
  if (state.selectedTid !== null) select.value = String(state.selectedTid);
}

function renderSelectedThread() {
  const view = state.threads.find((item) => item.thread.id === state.selectedTid);
  if (!view) return;
  const { thread, latest_snapshot: snap, latest_increment: inc } = view;
  $('threadTitle').textContent = thread.title || '尚未采集标题';
  $('threadLink').href = thread.url;
  $('threadTime').textContent = formatTime(thread.last_success_at);
  $('metricViews').textContent = formatNumber(snap?.views);
  $('metricReplies').textContent = formatNumber(snap?.replies);
  $('metricDownloads').textContent = formatNumber(snap?.downloads_total);
  $('deltaViews').textContent = formatDelta(inc?.views_delta);
  $('deltaReplies').textContent = formatDelta(inc?.replies_delta);
  $('deltaDownloads').textContent = formatDelta(inc?.downloads_delta);

  const metric = $('metricSelect').value;
  const granularity = $('granularitySelect').value;
  $('lineChart').src = chartURL(thread.id, { type: 'line', metric, format: 'svg' });
  $('barChart').src = chartURL(thread.id, { type: 'bar', metric, granularity, format: 'svg' });
  $('pieChart').src = chartURL(thread.id, { type: 'pie', metric: 'downloads', granularity, format: 'svg' });
}

async function connect() {
  state.apiBase = $('apiBase').value.trim().replace(/\/+$/, '');
  if (!state.apiBase) {
    setStatus('请先填写 API 地址', true);
    return;
  }
  const button = $('connectBtn');
  button.disabled = true;
  setStatus('正在连接公开只读 API…');
  try {
    const data = await fetchJSON('/api/v1/threads');
    state.threads = Array.isArray(data.threads) ? data.threads : [];
    if (state.threads.length === 0) {
      $('empty').hidden = false;
      $('content').hidden = true;
      setStatus('连接成功，但服务端还没有跟踪任何帖子');
      return;
    }
    $('empty').hidden = true;
    $('content').hidden = false;
    if (!state.threads.some((item) => item.thread.id === state.selectedTid)) {
      state.selectedTid = state.threads[0].thread.id;
    }
    renderThreadOptions();
    renderSelectedThread();
    setStatus(`连接成功 · ${state.threads.length} 个帖子 · ${new Date().toLocaleTimeString('zh-CN', { hour12: false })} 更新`);
  } catch (error) {
    $('content').hidden = true;
    $('empty').hidden = true;
    setStatus(`连接失败：${error.message}。请确认 API 地址可访问且已开启公开只读模式。`, true);
  } finally {
    button.disabled = false;
  }
}

function bindEvents() {
  $('connectBtn').addEventListener('click', connect);
  $('apiBase').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') connect();
  });
  $('threadSelect').addEventListener('change', (event) => {
    state.selectedTid = Number(event.target.value);
    renderSelectedThread();
  });
  $('metricSelect').addEventListener('change', renderSelectedThread);
  $('granularitySelect').addEventListener('change', renderSelectedThread);
  for (const id of ['lineChart', 'barChart', 'pieChart']) {
    $(id).addEventListener('error', () => setStatus('部分图表暂时没有数据，或图片加载失败', true));
  }
}

function init() {
  $('apiBase').value = apiBaseFromLocation();
  bindEvents();
  connect();
  // 静态页面不需要 WebSocket；定时刷新即可看到最新一次轮询结果。
  window.setInterval(() => {
    if (!document.hidden) connect();
  }, 5 * 60 * 1000);
}

init();
