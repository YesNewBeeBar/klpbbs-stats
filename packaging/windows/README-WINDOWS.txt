苦力怕论坛数据统计 · Windows 版
================================

推荐：运行 klpbbs-stats-amd64-installer.exe 安装，然后从开始菜单或桌面启动。
也可以直接运行免安装的 klpbbs-stats.exe（需要系统已安装 WebView2，Windows 11 通常自带）。

第一次使用：
1. 打开「帖子」页面，点击「添加帖子」，粘贴苦力怕论坛帖子链接。
2. 等待首次采集完成，在「数据总览」查看浏览量、评论量、附件下载量与图表。
3. 在「接口与设置」按需开启 HTTP API / 公开只读模式。

重要行为：
- 关闭主窗口只是缩到系统托盘并继续自动轮询；要彻底停止，请使用托盘菜单或左侧栏的「退出程序」。
- 开机自启默认关闭，可在「接口与设置」中开启。
- 数据保存在 %APPDATA%\klpbbs-stats\klpbbs.db；首次启动为空，不包含任何默认帖子或测试数据。
- 程序只读取公开页面上的统计数字，不会下载附件文件。

HTTP API：
- 默认监听 127.0.0.1:8787，默认不启用；需要在设置中开启。
- 公开只读模式开启后无需 Key，可直接给静态网页调用。
- 关闭公开只读模式后，远程请求需要 Authorization: Bearer <只读 Key>；Key 可在设置中创建和吊销。
- 公开只读模式会公开所有已跟踪帖子的统计数据；请只跟踪愿意公开的帖子。
- 要让公网网页访问，建议由 Nginx / Caddy 提供 HTTPS 反向代理；详见 docs\DEPLOYMENT.md。

附带的 klpbbs-cli.exe 是同一核心的命令行版本，适合脚本或 AI 使用：
  klpbbs-cli.exe --help
  klpbbs-cli.exe --json list

更多说明见 docs\ 目录，静态网页调用示例见 examples\static-widget\。
