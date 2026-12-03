#!/usr/bin/env bash
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR/backend"

echo "=========================================================="
echo " 启动本地网络中继网关 (Local Bridge) - 走本机 VPN/内网"
echo "=========================================================="

go build -o monitor-server ./cmd/server
./monitor-server -mode=bridge -port=28800 -config=configs/servers.json
