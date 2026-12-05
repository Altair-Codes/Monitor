#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"

CLEAN_WORKSPACE=false
for arg in "$@"; do
  if [ "$arg" = "--clean" ]; then
    CLEAN_WORKSPACE=true
  fi
done

VERSION="${VERSION:-1.0.0}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo dev)}"
BUILD_TIME="${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"

echo "=========================================================="
echo " 1. 编译前端产物并嵌入 Go 内存核心..."
echo "=========================================================="
cd frontend
if [ ! -d node_modules ]; then
  npm ci
fi
npm run build
cd "$DIR"

rm -rf backend/cmd/server/dist
mkdir -p backend/cmd/server/dist
cp -r frontend/dist/. backend/cmd/server/dist/

echo "=========================================================="
echo " 2. 编译自包含的 Go 核心引擎 (monitor-core v${VERSION})..."
echo "=========================================================="
cd backend
LDFLAGS="-s -w -X monitor-server/internal/version.Version=${VERSION} -X monitor-server/internal/version.Commit=${COMMIT} -X monitor-server/internal/version.BuildTime=${BUILD_TIME}"
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="$LDFLAGS" -o monitor-core-arm64 ./cmd/server
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags="$LDFLAGS" -o monitor-core-amd64 ./cmd/server
lipo -create -output monitor-core monitor-core-arm64 monitor-core-amd64
rm -f monitor-core-arm64 monitor-core-amd64
cd "$DIR"

echo "=========================================================="
echo " 3. 编译 Swift 原生 macOS 桌面外壳 (Monitor Universal)..."
echo "=========================================================="
mkdir -p desktop/build/bin
MIN_MACOS="11.0"
swiftc -O -target "arm64-apple-macos${MIN_MACOS}" -framework AppKit -framework CFNetwork -framework WebKit desktop/main.swift -o desktop/build/bin/Monitor-arm64
swiftc -O -target "x86_64-apple-macos${MIN_MACOS}" -framework AppKit -framework CFNetwork -framework WebKit desktop/main.swift -o desktop/build/bin/Monitor-x86_64
lipo -create -output desktop/build/bin/Monitor desktop/build/bin/Monitor-arm64 desktop/build/bin/Monitor-x86_64
rm -f desktop/build/bin/Monitor-arm64 desktop/build/bin/Monitor-x86_64

echo "=========================================================="
echo " 4. 组装 macOS 原生应用包 (Monitor.app)..."
echo "=========================================================="
APP_NAME="Monitor.app"
APP_DIR="desktop/build/${APP_NAME}"
rm -rf "$APP_DIR"
mkdir -p "${APP_DIR}/Contents/MacOS"
mkdir -p "${APP_DIR}/Contents/Resources"

cp desktop/Info.plist "${APP_DIR}/Contents/Info.plist"
echo -n "APPL????" > "${APP_DIR}/Contents/PkgInfo"
cp desktop/assets/AppIcon.icns "${APP_DIR}/Contents/Resources/AppIcon.icns"
cp desktop/build/bin/Monitor "${APP_DIR}/Contents/MacOS/Monitor"
cp backend/monitor-core "${APP_DIR}/Contents/MacOS/monitor-core"
chmod +x "${APP_DIR}/Contents/MacOS/Monitor"
chmod +x "${APP_DIR}/Contents/MacOS/monitor-core"
codesign --force --deep --sign - "$APP_DIR"
for bin in "${APP_DIR}/Contents/MacOS/Monitor" "${APP_DIR}/Contents/MacOS/monitor-core"; do
  ARCHS="$(lipo -archs "$bin")"
  if ! echo "$ARCHS" | grep -qw "x86_64" || ! echo "$ARCHS" | grep -qw "arm64"; then
    echo "错误: $bin 不是通用二进制 ($ARCHS)" >&2
    exit 1
  fi
done

if [ "$CLEAN_WORKSPACE" = false ]; then
  echo "=========================================================="
  echo " 5. 制作 macOS DMG 安装镜像 (Monitor.dmg)..."
  echo "=========================================================="
  DMG_STAGE="desktop/build/dmg_stage"
  rm -rf "$DMG_STAGE"
  mkdir -p "$DMG_STAGE"
  cp -R "$APP_DIR" "$DMG_STAGE/"
  ln -s /Applications "$DMG_STAGE/Applications"

  DMG_OUTPUT="$DIR/Monitor.dmg"
  rm -f "$DMG_OUTPUT"
  hdiutil create -volname "MultiServerMonitor" -srcfolder "$DMG_STAGE" -ov -format UDZO "$DMG_OUTPUT"
fi

echo "=========================================================="
echo " 6. 安装副本至 /Applications/Monitor.app..."
echo "=========================================================="
rm -rf "/Applications/${APP_NAME}" 2>/dev/null || true
cp -R "$APP_DIR" /Applications/

if [ "$CLEAN_WORKSPACE" = true ]; then
  echo "=========================================================="
  echo " 7. 清理工作区临时编译与打包产物..."
  echo "=========================================================="
  rm -rf desktop/build Monitor.dmg backend/monitor-core frontend/dist backend/cmd/server/dist/assets
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    git checkout -- backend/cmd/server/dist/index.html 2>/dev/null || true
  fi
fi

echo "=========================================================="
echo " 编译与安装完成！"
echo " 原生 App 路径: /Applications/${APP_NAME}"
echo "=========================================================="
