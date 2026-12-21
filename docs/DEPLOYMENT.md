# 部署说明

本文以 Ubuntu 24.04 + 已有 Nginx 的服务器为例；其他 Linux 发行版或自己的电脑也可以使用同样的原生二进制，只需换掉 systemd / 包管理命令。

## 0. 最快路径：使用安装脚本

服务器交付包里已经包含 `install-server.sh` 和面向服务器端的 `packaging/linux/SERVER-GUIDE.md`。解压后在该目录执行：

```bash
sudo bash install-server.sh --domain 你的主机名 --email 你的邮箱
```

脚本会完成用户/目录创建、二进制与 systemd 安装、公开只读设置、服务启动，并在提供 `--domain` 时复用现有 Nginx 新增独立站点、安装 Certbot 申请证书。`--email` 可省略。下面的章节是脚本执行的完整手动步骤与排查说明，适合需要逐步核对或脚本不适用时使用。

## 1. 准备二进制与文件

把交付包里的 `klpbbs`、`packaging/`、`docs/` 上传到服务器，例如放在 `/tmp/klpbbs-stats/`。下面的命令假设已经在该目录中。

```bash
sudo useradd --system --home-dir /var/lib/klpbbs-stats --shell /usr/sbin/nologin klpbbs 2>/dev/null || true
sudo install -d -o klpbbs -g klpbbs -m 750 /var/lib/klpbbs-stats
sudo install -m 755 klpbbs /usr/local/bin/klpbbs
sudo install -m 644 packaging/linux/klpbbs-stats.service /etc/systemd/system/klpbbs-stats.service
```

程序默认数据目录在用户目录下；systemd 单元显式使用 `/var/lib/klpbbs-stats`。手动执行 CLI 时也要带同样的 `--data-dir`，才能看到同一份数据。

## 2. 配置程序

先写入默认设置，再启动服务。这里以公开只读模式为例：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats settings set public_read true
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats settings set api_listen 127.0.0.1:8787
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats settings set rate_limit 120
```

`serve` 会读取这些保存的设置；程序默认只监听 `127.0.0.1:8787`，由 Nginx 对外提供 HTTPS。

启动 systemd 服务：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now klpbbs-stats
sudo systemctl status klpbbs-stats --no-pager
curl http://127.0.0.1:8787/healthz
```

添加帖子（会立即进行首次采集）：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats add 'https://klpbbs.com/thread-你的帖子ID-1-1.html'
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats list
```

日志：`sudo journalctl -u klpbbs-stats -f`。

## 3. 用现有 Nginx 提供 HTTPS

### 3.1 选一个主机名

需要一个能解析到服务器的**主机名**。没有自己的域名时，可以使用 `sslip.io` 的免费子域名：把公网 IP 的四个数字用短横线连接，后面加 `.sslip.io`。例如 IP 为 `a.b.c.d`，主机名就是 `a-b-c-d.sslip.io`。

`sslip.io` 不需要注册；它把 IP 编码在域名里。以后换成自己的域名时，只需要改 Nginx 配置和证书，不需要改程序。

### 3.2 新增独立 Nginx 站点

假设主机名为 `你的主机名`（替换成实际值）：

```bash
sudo cp packaging/nginx/klpbbs-api.conf /etc/nginx/conf.d/klpbbs-api.conf
sudo sed -i 's/__API_DOMAIN__/你的主机名/g' /etc/nginx/conf.d/klpbbs-api.conf
sudo nginx -t
sudo systemctl reload nginx
```

这份配置只增加一个按 `server_name` 匹配的站点，不会改动 `klp-console.conf`、`opencode.conf` 或它们监听的 8443/8444。

### 3.3 安装 Certbot 并签发证书

```bash
sudo apt update
sudo apt install -y certbot python3-certbot-nginx
sudo certbot --nginx -d 你的主机名
```

按提示选择把 HTTP 重定向到 HTTPS。Certbot 会在 `/etc/nginx/conf.d/klpbbs-api.conf` 中补全 443 SSL 配置并自动续期。完成后检查：

```bash
sudo nginx -t
sudo systemctl reload nginx
curl https://你的主机名/healthz
curl https://你的主机名/api/v1/threads
```

### 3.4 放行 443/TCP

Cloud 安全组需要允许 `443/TCP` 入方向；系统防火墙也要放行。Ubuntu 常见情况：

```bash
sudo ufw status
# 如果 ufw 是 active：
sudo ufw allow 443/tcp
```

如果使用 firewalld：

```bash
sudo firewall-cmd --permanent --add-service=https
sudo firewall-cmd --reload
```

从外网测试：

```bash
curl https://你的主机名/healthz
```

如果连接超时，通常是云安全组或系统防火墙仍在拦截 443，而不是程序没有启动。80 端口用于 Certbot HTTP-01 校验，也需要保持可达。

## 4. 让网页取数

公开只读模式开启后，静态网页直接请求：

```text
https://你的主机名/api/v1/threads
https://你的主机名/api/v1/threads/{帖子ID}
https://你的主机名/api/v1/threads/{帖子ID}/increments?granularity=day
https://你的主机名/api/v1/threads/{帖子ID}/chart?type=line&metric=views&format=svg
```

不需要 API Key；CORS 默认允许任意来源。完整说明见 [API.md](API.md)，静态调用示例见 `examples/static-widget/`。

如果不想公开，把公开只读模式关闭，再创建只读 Key：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats settings set public_read false
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats token create website
```

原始 Key 只显示一次。需要 Key 模式下，远程请求必须带 `Authorization: Bearer <Key>`；静态网页里的 `<img>` 不能发送请求头，建议由自己的后端或代理转发，或直接使用公开只读模式。

## 5. 其他人如何部署

### Linux（原生二进制 + 任意反向代理）

```bash
./klpbbs --data-dir ~/.local/share/klpbbs-stats serve --listen 127.0.0.1:8787 --public-read
```

前面放 Caddy（自动 HTTPS）的最小示例 `Caddyfile`：

```caddyfile
api.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

或者 Nginx 使用本仓库的 `packaging/nginx/klpbbs-api.conf` 模板。也可以不经过反向代理，在可信内网中直接监听其他地址，但公网请使用 HTTPS。

### Windows

运行 `klpbbs-stats.exe`，在「接口与设置」中开启内置只读 API；默认监听 `127.0.0.1:8787`，只允许本机访问。要给其他设备/网站访问，建议由本机的 Nginx、Caddy 或其他反向代理提供 HTTPS，或显式修改监听地址并理解暴露风险。

## 6. 备份、升级与排查

**备份**：数据全部在 `klpbbs.db`（可能同时有 `klpbbs.db-wal` / `klpbbs.db-shm`）。最简单可靠的方式是先停服务再复制整个数据目录：

```bash
sudo systemctl stop klpbbs-stats
sudo tar -czf klpbbs-backup-$(date +%F).tar.gz -C /var/lib klpbbs-stats
sudo systemctl start klpbbs-stats
```

**升级**：替换 `/usr/local/bin/klpbbs`，然后 `sudo systemctl restart klpbbs-stats`。数据库结构会在启动时自动创建/补齐缺失表。

**常见问题**：

- `401`：公开只读模式关闭，或缺少/写错 Bearer Key；确认设置后重启或重新请求。
- `404 no_data`：该帖子还没有成功采集，或附件下载数全部为 0/缺失，暂无图表可画。
- `403` / 采集异常：论坛拒绝访问或页面模板变化；程序会保留上次成功数据，5 分钟后自动重试一次，仍失败则等下一个正常周期。不要尝试绕过验证码或封锁。
- 443 超时：检查 Cloud 安全组、系统防火墙和 `sudo ss -lntp | grep ':443'`。
- 端口占用：`sudo ss -lntp | grep ':8787'`；修改 `api_listen` 或停止占用端口的程序。
- Certbot 失败：确认域名解析到本机、80/TCP 公网可达、Nginx 配置通过 `sudo nginx -t`。

## 7. 安全建议

- 程序不开放任何 HTTP 写接口；请保持这一点，不要把 CLI 管理能力暴露到公网。
- 公开只读模式会公开所有已跟踪帖子的统计；不要在这个部署里跟踪你不想公开的帖子。
- 不对 IP 做白名单；换 IP 不会失去访问权限。按 IP 的频率限制只用于防刷，可按需调整或关闭。
- 服务器上的 SSH / RDP 建议限制来源，不要长期对 `0.0.0.0/0` 开放。
