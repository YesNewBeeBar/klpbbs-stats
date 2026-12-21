# 静态网页调用示例

这个目录是一个零依赖的静态页面，只通过公开只读 HTTP API 取数，适合参考接入 GitHub Pages 或其他静态站点。

## 使用

1. 在运行程序的机器上开启「公开只读模式」，并确认反向代理已经把 API 暴露为浏览器信任的 HTTPS 地址。
2. 把本目录的 `index.html`、`styles.css`、`app.js` 放到你的静态站点，或把内容并入现有页面。
3. 打开页面后在顶部填写 API 地址，例如 `https://api.example.com`；也可以直接用 URL 参数：

   ```text
   https://your-site.example/widget/?api=https://api.example.com
   ```

   也可以修改 `app.js` 顶部的 `DEFAULT_API_BASE`，或在自己的脚本里设置 `window.KLPBBS_API_BASE`。

## 说明

- 示例使用 `/api/v1/threads` 读取帖子列表，并用 `/api/v1/threads/{tid}/chart` 直接显示服务端生成的 SVG 图表。
- `<img>` 不能发送 `Authorization` 请求头，所以示例需要「公开只读模式」。关闭公开模式后，请在自己的后端或代理中携带 `Authorization: Bearer <只读 Key>` 请求 API，或参考 API 文档用前端图表库自行绘制。
- 示例只展示公开统计，不包含任何默认帖子或测试数据。
