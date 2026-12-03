#!/usr/bin/env bash
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"

echo "=========================================================="
echo " 1. 编译前端产物并嵌入 Go 内存核心..."
echo "=========================================================="
cd frontend
npm run build
cd "$DIR"

rm -rf backend/cmd/server/dist
cp -r frontend/dist backend/cmd/server/dist

echo "=========================================================="
echo " 2. 编译自包含的 Go 核心引擎 (monitor-core)..."
echo "=========================================================="
cd backend
go build -ldflags="-s -w" -o monitor-core ./cmd/server
cd "$DIR"

echo "=========================================================="
echo " 3. 编译 Swift 原生 macOS 桌面外壳 (Monitor)..."
echo "=========================================================="
mkdir -p desktop/build/bin
swiftc -O -framework AppKit -framework WebKit desktop/main.swift -o desktop/build/bin/Monitor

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

echo "=========================================================="
echo " 6. 安装副本至 /Applications (可选直接启动)..."
echo "=========================================================="
rm -rf "/Applications/${APP_NAME}" 2>/dev/null || true
cp -R "$APP_DIR" /Applications/

echo "=========================================================="
echo " 🎉 编译打包完成！"
echo " 1. DMG 安装镜像: $DMG_OUTPUT"
echo " 2. 原生 App 路径: /Applications/${APP_NAME}"
echo "    可直接双击打开运行，或在终端执行: open -a Monitor"
echo "=========================================================="
