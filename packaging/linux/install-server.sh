#!/usr/bin/env bash
# KLPBBS Stats Linux 服务器安装脚本（Ubuntu 24.04 x86_64）
set -euo pipefail

DOMAIN=""
EMAIL=""

usage() {
  cat <<'EOF'
用法：
  sudo bash install-server.sh
      安装程序、创建 klpbbs 用户、启用 systemd 服务并开启公开只读 API。
      不会修改 Nginx；之后可按 SERVER-GUIDE.md 手动配置 HTTPS。

  sudo bash install-server.sh --domain 你的主机名 [--email 你的邮箱]
      在基础安装之外，复用现有 Nginx 新增独立站点，并安装 Certbot 申请证书。
      --domain 可以是免费子域名（如 a-b-c-d.sslip.io）或自己的域名。
      --email 可选；不填则使用 Certbot 的无邮箱注册参数。

选项：
  --domain <主机名>   同时配置 Nginx + Certbot HTTPS
  --email  <邮箱>     接收 Let's Encrypt 到期提醒（仅配合 --domain）
  -h, --help          显示本帮助
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --domain)
      [[ $# -ge 2 ]] || { echo "错误：--domain 后面需要主机名" >&2; exit 2; }
      DOMAIN="$2"
      shift 2
      ;;
    --domain=*)
      DOMAIN="${1#*=}"
      shift
      ;;
    --email)
      [[ $# -ge 2 ]] || { echo "错误：--email 后面需要邮箱" >&2; exit 2; }
      EMAIL="$2"
      shift 2
      ;;
    --email=*)
      EMAIL="${1#*=}"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "错误：未知参数 $1" >&2
      usage
      exit 2
      ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "错误：请使用 root 运行，例如 sudo bash install-server.sh" >&2
  exit 1
fi

if [[ "$(uname -s)" != "Linux" ]]; then
  echo "错误：此脚本只能在 Linux 上运行" >&2
  exit 1
fi

if [[ "$(uname -m)" != "x86_64" ]]; then
  echo "错误：此安装包是 amd64/x86_64 版本，当前架构为 $(uname -m)" >&2
  exit 1
fi

if [[ -n "$DOMAIN" && ! "$DOMAIN" =~ ^[A-Za-z0-9.-]+$ ]]; then
  echo "错误：主机名格式无效（只允许字母、数字、点和短横线）" >&2
  exit 2
fi

if [[ -n "$EMAIL" && ! "$EMAIL" =~ ^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$ ]]; then
  echo "错误：邮箱格式无效" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_SRC="$SCRIPT_DIR/klpbbs"
SERVICE_SRC="$SCRIPT_DIR/packaging/linux/klpbbs-stats.service"
NGINX_SRC="$SCRIPT_DIR/packaging/nginx/klpbbs-api.conf"
NGINX_CONF="/etc/nginx/conf.d/klpbbs-api.conf"
DATA_DIR="/var/lib/klpbbs-stats"

for required in "$BIN_SRC" "$SERVICE_SRC" "$NGINX_SRC"; do
  if [[ ! -f "$required" ]]; then
    echo "错误：缺少文件 $required。请在解压后的完整目录中运行本脚本。" >&2
    exit 1
  fi
done

if ! command -v curl >/dev/null 2>&1; then
  echo "安装 curl..."
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -y
  apt-get install -y curl
fi

echo "==> 1/5 创建系统用户与数据目录"
if ! id -u klpbbs >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin --no-create-home klpbbs
fi
install -d -o klpbbs -g klpbbs -m 750 "$DATA_DIR"

echo "==> 2/5 安装二进制与 systemd 单元"
if systemctl is-active --quiet klpbbs-stats 2>/dev/null; then
  systemctl stop klpbbs-stats
fi
install -m 755 "$BIN_SRC" /usr/local/bin/klpbbs
install -m 644 "$SERVICE_SRC" /etc/systemd/system/klpbbs-stats.service

echo "==> 3/5 写入默认设置（公开只读、仅监听本机 8787）"
runuser -u klpbbs -- /usr/local/bin/klpbbs --data-dir "$DATA_DIR" settings set public_read true
runuser -u klpbbs -- /usr/local/bin/klpbbs --data-dir "$DATA_DIR" settings set api_listen 127.0.0.1:8787
runuser -u klpbbs -- /usr/local/bin/klpbbs --data-dir "$DATA_DIR" settings set rate_limit 120

echo "==> 4/5 启动并设置开机自启"
systemctl daemon-reload
systemctl enable klpbbs-stats
systemctl restart klpbbs-stats

healthy=0
for _ in $(seq 1 20); do
  if curl -fsS --max-time 2 http://127.0.0.1:8787/healthz >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 1
done
if [[ "$healthy" -ne 1 ]]; then
  echo "错误：服务启动后没有通过本机健康检查。" >&2
  systemctl --no-pager status klpbbs-stats || true
  journalctl -u klpbbs-stats -n 40 --no-pager || true
  exit 1
fi
echo "本机健康检查通过："
curl -fsS http://127.0.0.1:8787/healthz
echo

if [[ -n "$DOMAIN" ]]; then
  echo "==> 5/5 配置现有 Nginx 与 HTTPS 证书"
  if ! command -v nginx >/dev/null 2>&1; then
    echo "警告：未找到 nginx。程序已安装并运行，但需要你手动配置反向代理与 HTTPS。" >&2
  else
    if ! command -v certbot >/dev/null 2>&1 || ! dpkg -s python3-certbot-nginx >/dev/null 2>&1; then
      echo "安装 Certbot 与 Nginx 插件..."
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -y
      apt-get install -y certbot python3-certbot-nginx
    fi

    if [[ -f "$NGINX_CONF" ]]; then
      echo "已存在 $NGINX_CONF，保留现有配置，不覆盖。"
      if ! grep -qE "server_name[[:space:]]+$DOMAIN" "$NGINX_CONF"; then
        echo "警告：现有 Nginx 配置的 server_name 与 $DOMAIN 不一致，请手动检查 $NGINX_CONF。" >&2
      fi
    else
      cp "$NGINX_SRC" "$NGINX_CONF"
      sed -i "s/__API_DOMAIN__/$DOMAIN/g" "$NGINX_CONF"
      nginx -t
      systemctl reload nginx
    fi

    if ! certbot certificates 2>/dev/null | grep -Fq "Domains: $DOMAIN"; then
      echo "正在为 $DOMAIN 申请证书..."
      if [[ -n "$EMAIL" ]]; then
        certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --redirect -m "$EMAIL"
      else
        certbot --nginx -d "$DOMAIN" --non-interactive --agree-tos --redirect --register-unsafely-without-email
      fi
    else
      echo "检测到已有证书，跳过签发。"
    fi

    nginx -t
    systemctl reload nginx
    if curl -fsS --max-time 10 "https://$DOMAIN/healthz" >/dev/null 2>&1; then
      echo "HTTPS 正常：https://$DOMAIN/healthz"
    else
      echo "警告：https://$DOMAIN/healthz 暂时无法从本机访问。" >&2
      echo "请检查云安全组和系统防火墙是否放行 443/TCP；80/TCP 也需要保持可达用于证书续期。" >&2
      echo "可检查：ss -lntp | grep ':443 '；sudo ufw status；sudo firewall-cmd --state" >&2
    fi
  fi
else
  echo "==> 5/5 跳过 Nginx 配置（未提供 --domain）"
  echo "要启用 HTTPS，请按 SERVER-GUIDE.md 的「Nginx + Certbot」步骤操作，"
  echo "或重新运行：sudo bash install-server.sh --domain 你的主机名 --email 你的邮箱"
fi

echo
echo "================ 安装完成 ================"
cat <<EOF
添加一个帖子（会立即首次采集）：
  sudo -u klpbbs /usr/local/bin/klpbbs --data-dir $DATA_DIR add 'https://klpbbs.com/thread-你的帖子ID-1-1.html'

查看跟踪列表：
  sudo -u klpbbs /usr/local/bin/klpbbs --data-dir $DATA_DIR list

查看服务状态 / 日志：
  sudo systemctl status klpbbs-stats --no-pager
  sudo journalctl -u klpbbs-stats -f

本机 API 自检：
  curl http://127.0.0.1:8787/api/v1/threads

公网 API（配置好 Nginx + 证书后）：
  https://你的主机名/api/v1/threads
EOF

if [[ -z "$DOMAIN" ]]; then
  cat <<'EOF'

手动配置 Nginx + HTTPS（在解压目录中执行，把 <你的主机名> 换成实际主机名）：
  sudo apt update && sudo apt install -y certbot python3-certbot-nginx
  sudo cp packaging/nginx/klpbbs-api.conf /etc/nginx/conf.d/klpbbs-api.conf
  sudo sed -i 's/__API_DOMAIN__/<你的主机名>/g' /etc/nginx/conf.d/klpbbs-api.conf
  sudo nginx -t && sudo systemctl reload nginx
  sudo certbot --nginx -d <你的主机名>
  curl https://<你的主机名>/healthz

并确认云安全组和系统防火墙已放行 443/TCP（80/TCP 也要保持可达）。
EOF
fi
