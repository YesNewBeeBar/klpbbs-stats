# 服务器端操作方式（Linux）

本说明面向 **Ubuntu 24.04 x86_64**，以及已经装有 Nginx 的服务器。按顺序复制命令即可；不需要 Docker，不需要改程序代码。

> 主机名说明：没有自己的域名时，可以用 `sslip.io` 免费子域名。把服务器公网 IP 的四个数字用短横线连接，再加 `.sslip.io`。例如公网 IP 是 `a.b.c.d`，主机名就是 `a-b-c-d.sslip.io`。它不需要注册；以后换自己的域名只改 Nginx 和证书。

## 第 0 步：上传并解压

把 `klpbbs-stats-server-linux-amd64.tar.gz` 上传到服务器，例如在 Windows 上执行：

```powershell
scp .\klpbbs-stats-server-linux-amd64.tar.gz root@你的服务器IP:/root/
```

登录服务器后解压：

```bash
cd /root
tar -xzf klpbbs-stats-server-linux-amd64.tar.gz
cd klpbbs-stats-server
```

下面所有命令都在解压后的 `klpbbs-stats-server` 目录中执行。

## 第 1 步：一键安装（推荐）

如果你已经有主机名（例如 `a-b-c-d.sslip.io`），一条命令完成程序安装、systemd、Nginx 新站点和 Certbot 证书：

```bash
sudo bash install-server.sh --domain 你的主机名 --email 你的邮箱
```

`--email` 可以省略（使用 Certbot 的无邮箱注册参数）；只安装程序、稍后自己配 Nginx 时，执行：

```bash
sudo bash install-server.sh
```

脚本会做这些事：

1. 创建系统用户 `klpbbs` 和数据目录 `/var/lib/klpbbs-stats`。
2. 安装 `/usr/local/bin/klpbbs` 和 `/etc/systemd/system/klpbbs-stats.service`。
3. 设置公开只读模式、仅监听 `127.0.0.1:8787`、默认限流 120 次/分钟/IP。
4. 启动并设置开机自启，检查 `http://127.0.0.1:8787/healthz`。
5. 如果传了 `--domain`：只新增 `/etc/nginx/conf.d/klpbbs-api.conf`，安装 Certbot 并签发证书；不会改现有其他项目的 Nginx 配置。

脚本可以重复执行；已有的 `/etc/nginx/conf.d/klpbbs-api.conf` 不会被覆盖。

## 第 2 步：确认 443/TCP 放行

程序本身只监听本机 `127.0.0.1:8787`；公网访问由 Nginx 的 443 端口提供。需要同时检查：

1. **云安全组**：入方向允许 `443/TCP`；`80/TCP` 也保持可达（Certbot 校验和续期需要）。
2. **系统防火墙**：

```bash
sudo ufw status
# 如果显示 active：
sudo ufw allow 443/tcp

# 如果使用 firewalld：
sudo firewall-cmd --permanent --add-service=https
sudo firewall-cmd --reload
```

从服务器或外网检查：

```bash
sudo ss -lntp | grep ':443 '
curl https://你的主机名/healthz
```

如果 `curl` 超时，但 `sudo ss -lntp | grep ':443 '` 能看到 nginx，则问题在云安全组或系统防火墙，不是程序没启动。

## 第 3 步：添加要跟踪的帖子

程序首次启动数据库为空，不会预置任何帖子。添加你自己的帖子链接（会立即首次采集）：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats add 'https://klpbbs.com/thread-你的帖子ID-1-1.html'
```

查看结果：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats list
curl https://你的主机名/api/v1/threads
```

## 第 4 步：让网站取数

公开只读模式已经开启，静态网页可直接请求，不需要 Key：

```text
https://你的主机名/api/v1/threads
https://你的主机名/api/v1/threads/{帖子ID}
https://你的主机名/api/v1/threads/{帖子ID}/increments?granularity=day
https://你的主机名/api/v1/threads/{帖子ID}/chart?type=line&metric=views&format=svg
```

完整字段与参数见同目录 `docs/API.md`；`examples/static-widget/` 是零依赖静态网页示例，可直接参考接入你的主页。

## 日常运维

```bash
# 服务状态与日志
sudo systemctl status klpbbs-stats --no-pager
sudo journalctl -u klpbbs-stats -f

# 重启 / 停止
sudo systemctl restart klpbbs-stats
sudo systemctl stop klpbbs-stats

# 手动采集所有帖子（脚本/AI 可加 --json，放在子命令前）
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats poll --all
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats --json list

# 导出与图表
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats export --out /tmp/all.json
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats chart 你的帖子ID --type line --metric views --format png --out /tmp/views.png

# 备份（先停服务，复制整个数据目录，再启动）
sudo systemctl stop klpbbs-stats
sudo tar -czf /root/klpbbs-backup-$(date +%F).tar.gz -C /var/lib klpbbs-stats
sudo systemctl start klpbbs-stats

# 升级：替换二进制后重启
sudo install -m 755 klpbbs /usr/local/bin/klpbbs
sudo systemctl restart klpbbs-stats
```

## 关闭公开只读模式（可选）

如果不想让所有人直接读取，关闭公开模式并创建只读 Key：

```bash
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats settings set public_read false
sudo -u klpbbs /usr/local/bin/klpbbs --data-dir /var/lib/klpbbs-stats token create website
```

原始 Key 只显示一次。之后远程请求需要 `Authorization: Bearer <Key>`；静态网页的 `<img>` 不能带请求头，需要由网站后端或代理转发，或者继续使用公开只读模式。

## 手动配置 Nginx + Certbot（不用一键脚本时）

```bash
sudo apt update
sudo apt install -y certbot python3-certbot-nginx
sudo cp packaging/nginx/klpbbs-api.conf /etc/nginx/conf.d/klpbbs-api.conf
sudo sed -i 's/__API_DOMAIN__/你的主机名/g' /etc/nginx/conf.d/klpbbs-api.conf
sudo nginx -t
sudo systemctl reload nginx
sudo certbot --nginx -d 你的主机名
```

这份 Nginx 配置只新增一个独立站点，不改动 `klp-console.conf`、`opencode.conf` 或它们使用的 8443/8444 端口。

## 常见问题

- **`401 unauthorized`**：关闭了公开只读模式，需要 Bearer Key；或重新开启 `public_read`。
- **`404 no_data`**：帖子还没有成功采集，或当前没有可画图表的数据。
- **采集异常**：查看 `list` 中的最近错误和日志；程序会保留上次成功数据，5 分钟后自动重试一次，仍失败则等下一个周期。不要尝试绕过验证码或封锁。
- **Certbot 失败**：确认主机名解析到本机、80/TCP 公网可达、`sudo nginx -t` 通过。
- **443 超时**：检查云安全组、系统防火墙和 `ss -lntp | grep ':443 '`。
- **SSH / RDP 对全网开放**：建议尽快限制来源 IP。
