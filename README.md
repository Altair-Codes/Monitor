# Multi-Server Monitor

跨云、跨内网的无探针（Agentless）分布式服务器监控与运维桌面控制台，支持 **macOS (Apple Silicon / Intel)** 与 **Windows (x64)** 原生桌面应用，并内置基于 GitHub Releases 的**双轨热更新引擎**。

---

## 核心特性

1. **零探针 Agentless 架构**
   - 目标 Linux 服务器无需安装任何常驻 Agent，仅通过标准 SSH 协议即可采集 CPU、内存、磁盘挂载点、系统负载、Docker 概要与备份文件状态。
2. **本机网络直通 (Local Bridge / Standalone)**
   - 采集与运维请求直接由用户本机网络栈发出，无需把内网主机暴露到公网；支持在「本机网络 (VPN)」与「服务端网络」之间切换。
3. **凭据本地安全加密隔离**
   - 主机账号、密码与 SSH 私钥仅在本机采用 `AES-256-GCM` 逐字段加密持久化（macOS：`~/Library/Application Support/MultiServerMonitor/servers.json` + 钥匙串托管主密钥；Windows：`%APPDATA%\MultiServerMonitor\servers.json` + DPAPI 保护主密钥），绝不存储于浏览器缓存，也不提交至代码仓库；支持口令加密的跨设备导入导出迁移。
4. **Docker 容器与镜像全生命周期管理**
   - 容器矩阵/表格双视图、实时 CPU/内存遥测、实时流式容器日志追踪（`docker logs -f`）、启停/重启/强制删除（含名称核对与倒计时二次防误删确认）。
   - 容器与对应本地镜像双向关联：在容器卡片直接查看对应镜像大小与同仓库版本数并一键跳转定位；镜像仓库支持「全部 / 使用中 / 未使用」筛选、搜索、导出 `.tar` 备份、悬空镜像清理。
5. **数据库与中间件智能雷达 & Nginx 拓扑**
   - 自动嗅探宿主机及容器内运行的 MySQL、PostgreSQL、Redis、RabbitMQ、Kafka、Nacos、Nginx 等中间件，支持 Nginx 配置树查看、语法检查（`nginx -t`）与宿主机服务实时日志流（`tail -f`）。
6. **备份文件巡检 & Web SSH 交互终端**
   - 自动扫描备份目录并按时效分级展示，支持一键触发远端备份指令；内置基于 `xterm.js` 的全双工 Web SSH 终端与操作审计日志。
7. **双轨热更新（GitHub Releases 驱动）**
   - **前端秒级热更新**：拉取 Release 的 `frontend-dist.tar.gz` 校验 SHA256 后解压至应用数据目录 `web-dist/`，刷新界面即可生效，无需重启应用或重装安装包。
   - **核心二进制自更新**：拉取对应平台的 `monitor-core` 校验 SHA256 后原子替换，桌面壳识别约定重启码后无缝热拉起新版核心。

---

## 桌面端安装与使用

### macOS
- 从 [Releases](https://github.com/Altair-Codes/Monitor/releases) 下载 `Monitor-macos.dmg`，将 `Monitor.app` 拖入「应用程序（`/Applications`）」即可运行。
- 本机开发环境建议**仅保留 `/Applications/Monitor.app`** 作为运行入口，仓库工作区不保留打包产物。

### Windows
- **安装版（推荐）**：从 [Releases](https://github.com/Altair-Codes/Monitor/releases) 下载 **`Monitor-Setup-windows-amd64.exe`**，双击按图形安装向导完成安装（自动创建桌面快捷方式，调用原生 WebView2 渲染，全程无黑窗口）。
- **绿色便携版**：亦可下载 `Monitor-windows-amd64.zip`，解压后双击 `Monitor.exe` 即可打开桌面控制台。
- 注：`monitor-core-windows-amd64.bin` / `frontend-dist.tar.gz` / `manifest.json` 仅供软件内自动热更新拉取使用，无需手动下载。

---

## 本地开发与构建指南

### 环境要求
- Go `1.22+`（当前工程基线 `1.26`）
- Node.js `20+` 与 `npm`
- macOS 打包需 Xcode Command Line Tools (`swiftc`)

### 1. 启动开发模式

```bash
# 1. 准备本地示例配置（servers.json 已被 .gitignore 忽略）
cp backend/configs/servers.example.json backend/configs/servers.json

# 2. 启动后端服务
cd backend
go run ./cmd/server -mode=standalone -port=28800

# 3. 另开终端启动前端热开发
cd frontend
npm install
npm run dev
```

### 2. 运行测试

```bash
# 后端单元测试与竞态检测
cd backend
go test -count=1 -race -v ./...

# 前端生产构建验证
cd frontend
npm run build
```

### 3. 双端桌面应用构建

```bash
# 构建 macOS Monitor.app 并安装到 /Applications（加上 --clean 可自动清理工作区临时产物）
bash desktop/build_dmg.sh --clean

# 在 macOS/Linux 上交叉编译 Windows 桌面端产物（输出至 dist-windows/）
bash scripts/build_windows.sh
```

### 4. 远程服务端部署（可选）

`scripts/deploy_remote.sh` 与 `backend/cmd/deploy/main.go` 完全通过环境变量注入目标主机与路径，不包含任何硬编码凭据：

```bash
export DEPLOY_HOST="your.server.ip"
export DEPLOY_PORT="22"
export DEPLOY_USER="ubuntu"
export DEPLOY_PASSWORD="your_ssh_password"
export DEPLOY_WEB_DIR="/var/www/monitor"
export DEPLOY_BIN_DIR="/opt/monitor-server"
./scripts/deploy_remote.sh
```

---

## GitHub Actions 自动发版

- **CI 持续集成（`.github/workflows/ci.yml`）**：推送或 PR 至 `main` 时自动运行 Go `-race` 测试、Vue 构建与 macOS/Linux/Windows 交叉编译检查。
- **自动发版（`.github/workflows/release.yml`）**：推送语义化标签（如 `git tag v1.1.0 && git push origin v1.1.0`）自动构建 `frontend-dist.tar.gz`、`Monitor-macos.dmg`、`Monitor-windows-amd64.zip` 与各平台 `monitor-core` 二进制，计算 SHA256 并生成 `manifest.json` 发布到 GitHub Releases，客户端即可通过右上角更新中心检测并热更新。

---

## 目录结构

```text
Monitor/
├── .github/workflows/        # CI 与多平台 Release 自动构建流水线
├── backend/                  # Go 核心引擎（SSH 连接池、采集、Docker、热更新、WebSocket）
│   ├── cmd/
│   │   ├── server/           # 服务入口（支持动态 web-dist 覆盖 + embed.FS 回退）
│   │   └── deploy/           # 基于环境变量的远程部署工具
│   ├── configs/
│   │   └── servers.example.json
│   └── internal/             # api, audit, backup, collector, config, detector, docker, sshpool, terminal, updater, version
├── desktop/
│   ├── main.swift            # macOS Swift/AppKit 原生 WKWebView 桌面壳与自更新守护
│   ├── Info.plist
│   ├── build_dmg.sh          # macOS 应用打包与安装脚本
│   └── windows/              # Windows 纯 Go WebView2 原生桌面壳与自更新守护
├── frontend/                 # Vue 3 + TypeScript + Element Plus（Apple 浅色工作台）
├── scripts/
│   ├── build_windows.sh      # Windows 双二进制交叉编译脚本
│   ├── deploy_remote.sh      # 远程服务端打包部署脚本
│   └── run_local_bridge.sh   # 本地 VPN 中继网关启动脚本
├── .gitignore
└── README.md
```

---

## 提交规范

本项目 Git 提交日志遵循 Conventional Commits 规范：

- `feat`: 新功能 (feature)
- `fix`: 修补 bug
- `docs`: 文档 (documentation)
- `style`: 格式 / 视觉样式调整
- `refactor`: 重构
- `chore`: 构建过程或辅助工具的变动
- `revert`: 撤销，版本回退
- `perf`: 性能优化
- `test`: 测试
- `improvement`: 改进
- `build`: 打包
- `ci`: 持续集成
