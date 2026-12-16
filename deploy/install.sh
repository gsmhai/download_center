#!/usr/bin/env bash
set -euo pipefail

# Ubuntu 26.04 (ARM64) One-Click Build & Deploy Script for download_center
DOMAIN="${DC_DOMAIN:-gsmhai.bbroot.com}"
ADMIN_USER="${DC_ADMIN_USER:-admin}"
ADMIN_PASS="${DC_ADMIN_PASS:-}"
SITE_TITLE="${DC_SITE_TITLE:-软件下载中心}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

INSTALL_BIN_DIR="/opt/download_center"
DATA_ROOT="/var/lib/download_center"
ENV_FILE="/etc/download_center.env"
SERVICE_NAME="download-center"

if [[ $EUID -ne 0 ]]; then
  echo "请使用 sudo 运行此脚本：sudo bash deploy/install.sh"
  exit 1
fi

echo "==> [1/6] 检查系统架构与依赖..."
ARCH="$(uname -m)"
echo "    检测到架构: ${ARCH}"
export DEBIAN_FRONTEND=noninteractive
apt-get update -y

if ! command -v go >/dev/null 2>&1; then
  echo "    正在安装 Go 编译环境..."
  apt-get install -y golang-go
fi
echo "    Go 版本: $(go version)"

if ! command -v caddy >/dev/null 2>&1; then
  echo "    正在安装 Caddy 2..."
  if apt-get install -y caddy; then
    echo "    已通过 Ubuntu 官方源安装 Caddy"
  else
    apt-get install -y debian-keyring debian-archive-keyring apt-transport-https curl gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' | tee /etc/apt/sources.list.d/caddy-stable.list >/dev/null
    apt-get update -y
    apt-get install -y caddy
  fi
fi
echo "    Caddy 版本: $(caddy version)"

echo "==> [2/6] 在服务器上原生编译 Go 二进制（零外部依赖 / CGO_ENABLED=0）..."
mkdir -p "${INSTALL_BIN_DIR}"
cd "${PROJECT_DIR}"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${INSTALL_BIN_DIR}/download_center.new" .
mv -f "${INSTALL_BIN_DIR}/download_center.new" "${INSTALL_BIN_DIR}/download_center"
chmod 755 "${INSTALL_BIN_DIR}/download_center"
echo "    编译完成: ${INSTALL_BIN_DIR}/download_center"

echo "==> [3/6] 创建运行用户与数据目录..."
if ! id -u downloadcenter >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin downloadcenter
fi
mkdir -p "${DATA_ROOT}/data" "${DATA_ROOT}/files"
chown -R downloadcenter:downloadcenter "${DATA_ROOT}"
chmod 750 "${DATA_ROOT}/data"
chmod 755 "${DATA_ROOT}/files"

echo "==> [4/6] 写入环境配置文件 ${ENV_FILE}..."
if [[ ! -f "${ENV_FILE}" ]]; then
  cat > "${ENV_FILE}" <<EOF
DC_LISTEN_ADDR=127.0.0.1:8080
DC_DOMAIN=${DOMAIN}
DC_SITE_TITLE=${SITE_TITLE}
DC_DATA_DIR=${DATA_ROOT}/data
DC_FILES_DIR=${DATA_ROOT}/files
DC_ADMIN_USER=${ADMIN_USER}
DC_ADMIN_PASS=${ADMIN_PASS}
DC_MAX_UPLOAD_MB=4096
DC_MAX_TRAFFIC_LOGS=50000
DC_TRUSTED_PROXIES=127.0.0.1,::1
EOF
  chown root:root "${ENV_FILE}"
  chmod 600 "${ENV_FILE}"
  echo "    已创建 ${ENV_FILE}"
else
  echo "    ${ENV_FILE} 已存在，保留原配置"
fi

echo "==> [5/6] 安装并启动 systemd 服务 (${SERVICE_NAME})..."
cp "${SCRIPT_DIR}/download-center.service" "/etc/systemd/system/${SERVICE_NAME}.service"
systemctl daemon-reload
systemctl enable "${SERVICE_NAME}"
systemctl restart "${SERVICE_NAME}"
sleep 1
systemctl --no-pager status "${SERVICE_NAME}" | head -n 12 || true

echo "==> [6/6] 配置 Caddy 自动 HTTPS (${DOMAIN})..."
mkdir -p /etc/caddy/conf.d
sed "s/{{DOMAIN}}/${DOMAIN}/g" "${SCRIPT_DIR}/Caddyfile.template" > "/etc/caddy/conf.d/${DOMAIN}.caddy"

if [[ ! -f /etc/caddy/Caddyfile ]] || ! grep -q "import /etc/caddy/conf.d/\*.caddy" /etc/caddy/Caddyfile; then
  if [[ -f /etc/caddy/Caddyfile ]] && grep -qE "^:80[[:space:]]*\{" /etc/caddy/Caddyfile; then
    cp /etc/caddy/Caddyfile "/etc/caddy/Caddyfile.bak.$(date +%s)"
    echo "import /etc/caddy/conf.d/*.caddy" > /etc/caddy/Caddyfile
  else
    printf "\nimport /etc/caddy/conf.d/*.caddy\n" >> /etc/caddy/Caddyfile
  fi
fi

caddy validate --config /etc/caddy/Caddyfile
systemctl enable caddy
systemctl reload caddy || systemctl restart caddy

if command -v ufw >/dev/null 2>&1 && ufw status | grep -q "Status: active"; then
  echo "    检测到 ufw 已启用，放行 80/tcp 和 443/tcp..."
  ufw allow 80/tcp
  ufw allow 443/tcp
fi

echo ""
echo "============================================================"
echo "部署完成！"
echo "  访问地址: https://${DOMAIN}"
echo "  后台入口: 点击页面右上角「登录」"
echo ""
if [[ ! -f "${DATA_ROOT}/data/store.json" ]] || [[ -z "${ADMIN_PASS}" ]]; then
  echo "如果这是首次安装且未设置 DC_ADMIN_PASS，请查看初始密码："
  echo "  sudo journalctl -u ${SERVICE_NAME} -n 30 --no-pager"
fi
echo ""
echo "注意：请确保域名 ${DOMAIN} 的 A 记录已指向本机公网 IP，"
echo "      且云厂商安全组/防火墙已放行 TCP 80 和 443 端口！"
echo "============================================================"
