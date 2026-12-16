#!/usr/bin/env bash
set -euo pipefail

# Quick rebuild & restart after `git pull` on the ARM64 server
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
INSTALL_BIN_DIR="/opt/download_center"
SERVICE_NAME="download-center"

if [[ $EUID -ne 0 ]]; then
  echo "请使用 sudo 运行：sudo bash deploy/update.sh"
  exit 1
fi

cd "${PROJECT_DIR}"
echo "==> 重新编译 download_center..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${INSTALL_BIN_DIR}/download_center.new" .
mv -f "${INSTALL_BIN_DIR}/download_center.new" "${INSTALL_BIN_DIR}/download_center"
chmod 755 "${INSTALL_BIN_DIR}/download_center"

echo "==> 重启服务..."
systemctl restart "${SERVICE_NAME}"
systemctl --no-pager status "${SERVICE_NAME}" | head -n 10
echo "==> 更新完成！"
