# 架构与实现说明

## 总体结构

```text
                     ┌─────────────────────────────┐
   Linux CLI / AI ──▶│  service（轮询/增量/导出）   │
                     │  forum 抓取 → 解析 → SQLite │
   Windows GUI ─────▶│  Wails 绑定                  │
                     └──────────────┬──────────────┘
                                    │ 只读查询
                                    ▼
                         internal/api（net/http）
                       /api/v1/*  JSON / SVG / PNG / CSV
                                    ▲
                     静态网页 / 其他程序（CORS）
```

`cmd/klpbbs` 和 `desktop` 都使用 `internal/service`、`internal/store`、`internal/forum`、`internal/aggregate`、`internal/chart`、`internal/api`。

## 采集流程

1. `forum.ParseThreadURL` 只接受 `klpbbs.com` / `www.klpbbs.com` 的帖子链接，提取帖子 ID；不把用户输入的任意 URL 直接交给 HTTP 客户端。
2. `forum.Scraper` 先以移动浏览器 User-Agent 请求公开的 `forum.php?mod=viewthread&tid=…&mobile=2`，得到 WAP 模板；失败时用桌面浏览器 User-Agent 重试同一公开入口，得到 PC 模板。不使用 Cookie、不登录。
3. `forum.ParseHTML` 同时支持两套公开模板：
   - PC：可见统计 `.klp-vstat[title=查看/回复]`，缺失时回退 JSON-LD；附件只取首帖 `.klp-post-first` 内的 `span[id^=attach_]`，图片附件 `aimg_` 不计。
   - WAP：`…回复 …阅读` 文本；附件只取「全部评论」之前的主楼 `.comiis_attach`，从 `aid` 的 base64 解码附件 ID。
4. 缺失的浏览、回复或附件下载次数保存为 `NULL`；附件下载合计只有在所有当前附件都显示下载次数时才计算，否则也是 `NULL`。
5. `service.PollThread` 串行执行，同一时刻只抓一个帖子。成功时在一个 SQLite 事务中写入快照、附件、增量并更新帖子状态；失败时只更新状态和下次重试时间，不覆盖上次成功数据。

## 增量算法

`aggregate.ComputeIncrement` 接收当前快照和基线：

- `views`、`replies`：与最近一次非空观测比较。首次出现或之前一直缺失时为基线，增量 0；下降时原始变化保留为负数，增量 0，异常标记 `true`。
- 附件：按 `aid` 匹配。只有在上一次快照中也存在、且之前有非空下载次数时才计算非负差值；新出现或消失后重新出现的附件首次只建基线。消失的附件不参与当前合计，也不从新增倒扣。
- 附件下载合计新增：只累加匹配附件的非负差值；`downloads_raw_change` 是合计的带符号变化，便于审计。
- 基线只在观测到非空值时更新；缺失不补零、不参与差值。

周期聚合 `aggregate.Aggregate` 使用配置时区（`time.LoadLocation`，Windows/Linux 均内嵌 `time/tzdata`）：

- `poll`：每次成功采集一条，标签到秒。
- `day`：当地自然日；`week`：周一开始的 ISO 周；`month`：自然月。
- 只返回至少有一次采集的周期；当前周期 `in_progress=true`。指标在该周期内全缺失时为 `null`，部分缺失时求和并标 `*_partial=true`。

## 数据库

SQLite 使用纯 Go 驱动 `modernc.org/sqlite`，单连接串行访问，开启外键、WAL 和 5 秒 busy timeout。

| 表 | 内容 |
| --- | --- |
| `settings` | 键 `app` 保存 JSON 设置 |
| `threads` | 帖子 ID、标题、间隔、状态、最近尝试/成功、错误、下次采集时间、重试标记 |
| `snapshots` | 每次成功采集的浏览、回复、附件合计、来源、状态、提示 |
| `snapshot_attachments` | 快照内每个附件的文件名、大小文本、下载次数、顺序 |
| `increments` | 每次采集的三项增量、带符号原始变化、异常标记、附件增量 JSON |
| `api_tokens` | 只读 Key 的名称、前缀、SHA-256 哈希、创建/最近使用/吊销时间 |

删除帖子时外键级联删除快照、附件和增量。

## 调度与失败策略

- 新帖子 `next_poll_at=now`，立即首次采集；成功后下一次为 `now + interval`。
- 默认间隔 3600 秒，可全局设置或按帖子覆盖（60 秒 – 30 天）。
- 失败：第一次失败安排 5 分钟后重试一次；重试仍失败则等下一个正常周期（从失败时刻起算一个间隔）。成功会清零连续失败计数和错误。
- 调度器每 5 秒检查到期任务，单线程依次采集，帖子之间间隔 1 秒；Windows 托盘常驻时继续运行，Linux 由 systemd 常驻。
- 页面局部缺失属于成功采集（`partial`），不触发失败重试，缺失指标按上面的规则保留 `null`。

## 图表

- 使用 `go-chart/v2` 生成 SVG/PNG，内嵌 Noto Sans SC 子集字体（75 KB），保证 Linux 无系统字体时中文可读。
- 折线图只连接连续非空观测，缺失处断开，不画成 0；柱状图按周期显示新增；饼图只包含最新快照中下载次数大于 0 的附件。
- 支持 light/dark 中性主题；Windows 界面使用单色线性 ECharts 图表，导出时调用后端生成同口径的灰阶 PNG/SVG。

## HTTP API 与安全

- `api.Server` 使用 Go 1.22+ `net/http` 路由，只注册 GET；OPTIONS 由中间件处理，其他方法由 ServeMux 返回 405。
- 公开只读模式无需凭证；关闭后除健康检查、元信息和 OpenAPI 外都要求 Bearer Key。
- 公开响应通过单独的 DTO 输出，不包含 `last_error`、连续失败次数、配置、密钥或内部日志。
- CORS 来源默认 `*`，可配置逗号分隔的白名单；限流使用内存令牌桶，默认 120 次/分钟/IP，支持关闭。
- 没有远程写接口、没有 webhook；Key 不绑定 IP。

## Windows 桌面端

- `desktop/main.go` 用 Wails 嵌入前端构建产物，`HideWindowOnClose=true` 让关闭主窗口只隐藏。
- `energye/systray` 提供托盘菜单：显示主窗口、立即采集全部、退出。明确退出或点击界面「退出程序」才调用 `runtime.Quit`。
- 启动时打开 `%APPDATA%\klpbbs-stats\klpbbs.db`，启动调度器；若设置 `api_enabled=true` 则启动内置 API，设置修改后立即重启 API。
- 开机自启通过 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 写入 `KLPBBSStats` 值，默认关闭；保存设置时同步。
- 前端通过 `window.go.main.App.*` 调用 Wails 绑定，监听 `data-updated` 事件并每 15 秒兜底刷新；Ant Design 跟随系统明暗主题。

## 已知边界

- 论坛页面模板由第三方维护；如果模板改版导致统计字段无法识别，程序会记录“异常”并保留上次成功数据，需要更新解析器。
- 只采集公开页面展示的数字，无法验证论坛内部统计口径（例如是否过滤机器人访问）；这些数字按页面原值保存。
- 图表折线在 Windows 界面中默认显示最近 5000 个快照；更早数据仍保存在数据库并可通过 API/导出获取。
