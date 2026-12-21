# HTTP API 文档

基础路径：`/api/v1`。运行中的服务也提供机器可读的 OpenAPI：`GET /api/v1/openapi.json`，本目录的 `openapi.json` 是同一份规范。

## 权限模型

- **公开只读模式**（`api_public_read=true`）：`/api/v1/*` 的 GET 接口无需凭证，返回所有已跟踪帖子的公开统计数据。CORS 默认 `*`，不做 IP 白名单。
- **需要 Key 模式**（`api_public_read=false`）：除 `/healthz`、`/api/v1/meta`、`/api/v1/openapi.json` 外，请求必须携带 `Authorization: Bearer <只读 Key>`。
- Key 不绑定 IP；可创建多个、可单独吊销。原始 Key 只在创建时显示一次，数据库只保存 SHA-256 哈希。
- **HTTP 接口没有任何写操作**：不能通过 API 添加/删除帖子、修改设置或管理 Key；这些操作只能在服务器本机 CLI 或 Windows GUI 中完成。
- 防刷：按 IP 的短时令牌桶限流（公开模式按来源 IP，Key 模式按 Key）；只决定请求频率，不决定权限。`api_rate_limit_per_minute=0` 可关闭。
- 服务端在反向代理后运行时，只信任来自本机回环地址的 `X-Forwarded-For` / `X-Real-IP`，用于限流计数。

## 时间与缺失值

- 时间字段为 RFC3339 字符串；数据库以 UTC 保存。
- 累计值、增量、附件下载次数在页面缺失时为 `null`，不会变成 `0`。
- 增量周期按服务设置的时区切分（默认 `Asia/Shanghai`）。`day` / `week` / `month` 的 `period_start` / `period_end` 带该时区偏移；`week` 从周一开始。
- `from` / `to` 支持 RFC3339，也支持 `YYYY-MM-DD`（按服务时区解释；`to` 的日期包含当天全天）。区间为 `[from, to)`。
- 没有采集的周期不会出现在结果里，不补零。当前未结束周期 `in_progress=true`。

## 端点

### `GET /healthz`

健康检查，不需要 Key。返回 `{"status":"ok"}`。

### `GET /api/v1/meta`

版本、时区、公开只读状态、限流配置和可用粒度。不需要 Key。

### `GET /api/v1/threads`

列出所有已跟踪帖子，返回 `threads` 数组。每一项包含：

- `thread`：`id`、`url`、`title`、`interval_seconds`、`status`（`pending|ok|partial|error`）、`last_attempt_at`、`last_success_at`、`next_poll_at`、`created_at`。**不包含** `last_error` 或连续失败次数。
- `latest_snapshot`：最新快照，或 `null`。
- `latest_increment`：最近一次增量，或 `null`。

### `GET /api/v1/threads/{tid}`

单个帖子的最新值、附件明细和最近一次增量。

### `GET /api/v1/threads/{tid}/history`

查询参数：

- `from`、`to`：可选时间范围。
- `limit`：1–5000，默认 1000；返回范围内最近的 N 条快照，按时间升序。

返回 `{"thread_id":123,"snapshots":[...]}`。

### `GET /api/v1/threads/{tid}/increments`

查询参数：

- `granularity`：`poll`、`day`、`week`、`month`，默认 `day`。
- `from`、`to`：可选时间范围。

返回 `{"thread_id":123,"granularity":"day","periods":[...]}`。每个周期包含：

```json
{
  "period_start": "2026-12-20T00:00:00+08:00",
  "period_end": "2026-12-21T00:00:00+08:00",
  "label": "2026-12-20",
  "in_progress": false,
  "poll_count": 24,
  "views_delta": 320,
  "replies_delta": 5,
  "downloads_delta": 18,
  "views_partial": false,
  "replies_partial": false,
  "downloads_partial": false
}
```

某个指标在周期内全部缺失时，该增量为 `null`；部分缺失时仍返回已知部分之和，并把对应 `*_partial` 设为 `true`。

### `GET /api/v1/threads/{tid}/chart`

生成静态图表，返回图片字节。

| 参数 | 值 | 默认 | 说明 |
| --- | --- | --- | --- |
| `type` | `line` / `bar` / `pie` | `line` | 折线（累计）/ 柱状（增量）/ 饼图（最新附件下载占比） |
| `metric` | `views` / `replies` / `downloads` | `views` | `pie` 忽略此参数 |
| `granularity` | `poll` / `day` / `week` / `month` | `day` | 仅 `bar` 使用 |
| `format` | `svg` / `png` | `svg` | 输出格式 |
| `theme` | `light` / `dark` | `light` | 配色 |

没有可绘制数据时返回 `404`，错误码 `no_data`。图表缓存 60 秒。

### `GET /api/v1/threads/{tid}/export`

- `format=json`（默认）：返回该帖子的 `thread`、`snapshots`、`increments` 完整 JSON。
- `format=csv`：返回快照 CSV，每个附件一行；没有附件的快照仍有一行空附件字段。`null` 在 CSV 中为空字符串。

### `GET /api/v1/export`

返回全部帖子、快照与增量的 JSON：`{"exported_at":"...","threads":[...]}`。

## 错误格式

```json
{
  "error": {
    "code": "not_found",
    "message": "帖子不存在"
  }
}
```

常见状态码：`400` 参数无效；`401` 缺少/无效/已吊销 Key；`404` 帖子不存在或没有图表数据；`405` 使用了非 GET/OPTIONS 方法；`429` 触发限流（带 `Retry-After`）；`500` 内部错误（不暴露内部细节）。

## 调用示例

### JavaScript（静态网页，公开只读模式）

```js
const API = 'https://api.example.com';

const { threads } = await fetch(`${API}/api/v1/threads`).then((r) => r.json());
const tid = threads[0].thread.id;

const detail = await fetch(`${API}/api/v1/threads/${tid}`).then((r) => r.json());
console.log(detail.latest_snapshot.views, detail.latest_increment.views_delta);

const chartUrl = `${API}/api/v1/threads/${tid}/chart?type=line&metric=views&format=svg&theme=light`;
document.querySelector('#chart').src = chartUrl;
```

### JavaScript（需要 Key 模式）

```js
const response = await fetch(`${API}/api/v1/threads`, {
  headers: { Authorization: `Bearer ${readOnlyKey}` },
});
const data = await response.json();
```

浏览器端使用 Key 时，Key 对访客可见；公开统计数据建议直接使用公开只读模式，把 Key 留在自己的后端或代理中。

### curl

```bash
curl 'https://api.example.com/api/v1/threads/12345/increments?granularity=week&from=2026-01-01&to=2026-12-31'
curl -H 'Authorization: Bearer klp_xxx' 'https://api.example.com/api/v1/threads'
curl -o chart.png 'https://api.example.com/api/v1/threads/12345/chart?type=bar&metric=downloads&granularity=day&format=png&theme=dark'
```

## 创建与吊销 Key（服务器本机 CLI）

```bash
klpbbs --data-dir /var/lib/klpbbs-stats token create website
klpbbs --data-dir /var/lib/klpbbs-stats token list
klpbbs --data-dir /var/lib/klpbbs-stats token revoke 1
```
