# KLPBBS Stats · 苦力怕论坛数据获取程序

输入苦力怕论坛帖子链接，采集**浏览量、评论量、附件下载量**，按每次抓取 / 每日 / 每周 / 每月计算新增量，生成折线图、柱状图、饼图，并通过只读 HTTP API 把数据提供给网页或其他程序。

程序分为两套独立部署：

- **Linux 无界面版**：原生二进制 + 完整 CLI + 只读 HTTP API + systemd，适合服务器和 AI 通过命令行操作。
- **Windows 桌面版**：Wails + React + Ant Design + ECharts，跟随系统的浅色 / 深色中性界面；支持最近两次采集对比、增量、图表导出与托盘常驻。

两套版本共享同一套 Go 核心与 SQLite 数据结构。每个部署都是单人使用，不包含账号系统，也没有两端云同步。

## 功能

- 手动添加 `klpbbs.com` 帖子链接，支持 `thread-12345-1-1.html`、`forum.php?mod=viewthread&tid=12345` 和移动页链接。
- 首次采集立即建立基线，之后默认每 1 小时自动轮询，可全局或按帖子调整。
- 采集口径：页面展示的累计浏览数、回复数、原帖可下载附件的下载次数及合计；缺失记 `null`，不补零。
- 增量：每次抓取、每日、每周、每月；首次只建基线；计数回退标记异常并重建基线；新出现或重新出现的附件不把历史累计误算成新增。
- 图表：单色累计趋势折线图、增量柱状图、灰阶附件下载占比饼图；支持 PNG / SVG 导出。
- 只读 HTTP API：公开只读模式无需 Key；关闭后需要只读 Bearer Key；不提供任何远程写接口。
- Windows 系统托盘：关闭窗口缩到托盘并继续轮询，明确退出才停止；开机自启默认关闭。
- 不登录论坛、不绕过验证码、不下载附件文件、不预置任何帖子或测试数据。

## 目录

```text
cmd/klpbbs/                Linux / 通用命令行入口
internal/forum/            链接识别、公开页面解析、抓取器
internal/store/            SQLite 持久化
internal/aggregate/        增量与周期聚合
internal/service/          轮询、失败退避、导出、图表编排
internal/chart/            SVG / PNG 静态图表
internal/api/              只读 HTTP API 与 OpenAPI 文档
desktop/                   Windows Wails 桌面端（React + Ant Design + ECharts）
examples/static-widget/    零依赖静态网页调用示例
packaging/                 systemd 单元、Nginx 配置模板
docs/                      API、部署、架构说明
```

## 快速开始

### Windows

1. 运行 `klpbbs-stats.exe`（交付包中的 Windows 版本）。
2. 在「帖子」页面点击「添加帖子」，粘贴一个苦力怕论坛帖子链接，等待首次采集完成。
3. 在「数据总览」切换帖子、指标和增量粒度，查看折线图、柱状图和饼图。
4. 在「接口与设置」开启 HTTP API 与公开只读模式；需要给网站远程访问时，按 [部署说明](docs/DEPLOYMENT.md) 配置 HTTPS 反向代理。

关闭主窗口只是缩到系统托盘；要停止轮询和 API，请在托盘菜单或左侧栏选择「退出程序」。

### Linux

交付包中的 `klpbbs` 是 Ubuntu 24.04 x86_64 原生二进制，不依赖 Docker，也不依赖系统字体（图表字体已内嵌）。

```bash
# 添加帖子并立即采集
./klpbbs --data-dir ./data add 'https://klpbbs.com/thread-你的帖子ID-1-1.html'

# 查看跟踪列表与最新数据
./klpbbs --data-dir ./data list
./klpbbs --data-dir ./data show 你的帖子ID

# 立即采集到期的帖子；--all 表示采集全部
./klpbbs --data-dir ./data poll
./klpbbs --data-dir ./data poll --all

# 查看增量与生成图表
./klpbbs --data-dir ./data increments 你的帖子ID --granularity day
./klpbbs --data-dir ./data chart 你的帖子ID --type line --metric views --format png --out views.png

# 启动自动轮询与 HTTP API（公开只读）
./klpbbs --data-dir ./data serve --listen 127.0.0.1:8787 --public-read
```

`--json` 放在子命令前可输出机器可读 JSON，例如 `klpbbs --json list`；AI 或脚本可结合退出码判断结果。第一版不提供 MCP。

完整的服务器安装、systemd、Nginx、Certbot 与防火墙步骤见 [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)。

服务器交付包内另有 [packaging/linux/SERVER-GUIDE.md](packaging/linux/SERVER-GUIDE.md) 和可选的 `install-server.sh` 一键脚本：解压后执行 `sudo bash install-server.sh --domain 你的主机名 --email 你的邮箱`，即可完成程序安装并复用现有 Nginx 配置 HTTPS。

## CLI 速查

| 命令 | 作用 |
| --- | --- |
| `add [--no-poll] <链接>...` | 添加一个或多个帖子，默认立即首次采集 |
| `remove <帖子ID>` | 删除帖子及全部历史 |
| `list` / `show <帖子ID>` | 列出跟踪帖子 / 查看单个帖子详情 |
| `poll [--all] [帖子ID...]` | 立即采集指定帖子、到期帖子或全部帖子 |
| `history <帖子ID>` | 历史快照，支持 `--from --to --limit` |
| `increments <帖子ID>` | 增量，`--granularity poll\|day\|week\|month` |
| `chart <帖子ID>` | 生成 PNG/SVG，`--type line\|bar\|pie`、`--metric views\|replies\|downloads`、`--theme light\|dark` |
| `export [帖子ID]` | 导出 JSON 或单个帖子的快照明细 CSV |
| `serve` | 启动调度器与 HTTP API |
| `settings get` / `settings set <键> <值>` | 读取/修改设置 |
| `token create <名称>` / `token list` / `token revoke <ID>` | 管理只读 Bearer Key |

设置键：`interval`（默认轮询秒数）、`timezone`、`api_listen`、`public_read`、`allow_origins`、`rate_limit`、`api_enabled`、`auto_start`。

## 增量口径

- 第一次成功采集只建立基线，新增量为 `0`；缺失指标仍为 `null`。
- 浏览、回复只计算相邻成功观测的非负差值；下降时保存带符号的原始变化并标记异常，当次新增记 `0`，以新值重建基线。
- 附件按附件 ID 匹配，只统计同一附件连续两次都存在且上涨的差值；新出现或重新出现的附件首次只建基线；附件消失不从新增倒扣。
- 缺失指标不更新基线、不参与差值；恢复后与上一次已知值比较，增量归到实际观察到它的那次采集。
- 每日/每周/每月按配置时区（默认 `Asia/Shanghai`）自然周期求和，周一为一周开始；当前周期标注 `in_progress`；没有采集的周期不返回，不补零。

## API 与网页调用

开启「公开只读模式」后，任何人无需 Key 即可读取所有已跟踪帖子的公开统计数据：

```bash
curl http://127.0.0.1:8787/api/v1/threads
curl 'http://127.0.0.1:8787/api/v1/threads/12345/increments?granularity=day'
curl -o chart.svg 'http://127.0.0.1:8787/api/v1/threads/12345/chart?type=line&metric=views&format=svg'
```

公开模式关闭时，远程读取需要：

```http
Authorization: Bearer <只读 Key>
```

完整端点、参数与返回字段见 [docs/API.md](docs/API.md) 和运行时的 `/api/v1/openapi.json`。`examples/static-widget/` 提供了一个可直接参考的静态网页示例。

## 测试与构建

```bash
# Go 测试
go test ./...

# Linux 无界面二进制（纯 Go，可交叉编译）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o klpbbs ./cmd/klpbbs

# Windows 桌面端（需要 Go、Node.js、Wails v2 与 WebView2）
cd desktop/frontend && npm install && npm run build
cd .. && wails build -platform windows/amd64
```

自动测试覆盖链接解析、PC/WAP 页面解析、失败回退、增量与周期聚合、轮询失败退避、API 鉴权/CORS/限流、导出与图表渲染。真实帖子只用于开发阶段的手工验证，不会写入发布包或默认数据库。

## 许可与数据说明

- 图表内嵌的 Noto Sans SC 子集字体遵循 SIL Open Font License 1.1，许可文本见 `internal/chart/assets/OFL.txt`。
- 程序只读取公开页面上的统计数字；数据归原论坛与帖子作者所有，请遵守论坛规则并合理设置轮询频率。
- 发布包不包含任何默认帖子、测试链接、Cookie、API Key 或预采集数据。
