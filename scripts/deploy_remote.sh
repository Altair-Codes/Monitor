#!/usr/bin/env bash
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"

if [ -z "${DEPLOY_HOST:-}" ] || [ -z "${DEPLOY_USER:-}" ] || [ -z "${DEPLOY_PASSWORD:-}" ] || [ -z "${DEPLOY_WEB_DIR:-}" ]; then
  echo "请先设置部署环境变量: DEPLOY_HOST, DEPLOY_USER, DEPLOY_PASSWORD, DEPLOY_WEB_DIR (可选: DEPLOY_PORT, DEPLOY_BIN_DIR, DEPLOY_NGINX_PROXY_CONF)"
  exit 1
fi

echo "=========================================================="
echo " 1. 编译前端产物..."
echo "=========================================================="
cd frontend
npm run build

echo "=========================================================="
echo " 2. 打包前端产物..."
echo "=========================================================="
cd "$DIR"
tar -czf frontend.tar.gz -C frontend/dist .

echo "=========================================================="
echo " 3. 交叉编译 Linux AMD64 Go 后端..."
echo "=========================================================="
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o monitor-server-linux-amd64 ./cmd/server

echo "=========================================================="
echo " 4. 上传并部署至目标服务器 (${DEPLOY_HOST})..."
echo "=========================================================="
go run ./cmd/deploy/main.go
