#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"

VERSION="${VERSION:-1.0.0}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo dev)}"
BUILD_TIME="${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
OUT_DIR="${OUT_DIR:-$DIR/dist-windows}"

echo "=========================================================="
echo " 1. 构建前端产物并同步至内嵌目录..."
echo "=========================================================="
cd "$DIR/frontend"
npm run build

rm -rf "$DIR/backend/cmd/server/dist/assets"
cp -r "$DIR/frontend/dist/." "$DIR/backend/cmd/server/dist/"

mkdir -p "$OUT_DIR"

echo "=========================================================="
echo " 2. 交叉编译 Windows Core (monitor-core.exe)..."
echo "=========================================================="
cd "$DIR/backend"
LDFLAGS="-H=windowsgui -s -w -X monitor-server/internal/version.Version=${VERSION} -X monitor-server/internal/version.Commit=${COMMIT} -X monitor-server/internal/version.BuildTime=${BUILD_TIME}"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="$LDFLAGS" -o "$OUT_DIR/monitor-core.exe" ./cmd/server

echo "=========================================================="
echo " 3. 交叉编译 Windows 原生桌面壳 (Monitor.exe)..."
echo "=========================================================="
cd "$DIR/desktop/windows"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui -s -w -X main.shellVersion=${VERSION}" -o "$OUT_DIR/Monitor.exe" .
cp "$DIR/desktop/assets/AppIcon.ico" "$OUT_DIR/AppIcon.ico"

echo "=========================================================="
echo " Windows 构建完成: $OUT_DIR"
ls -lh "$OUT_DIR"
echo "=========================================================="
