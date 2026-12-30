<div align="center">

<img src="desktop/assets/AppIcon_1024.png" alt="Multi-Server Monitor Logo" width="96" height="96" />

# Multi-Server Monitor

**跨云、跨内网的无探针（Agentless）分布式服务器监控与一体化运维桌面工作台**

支持 **macOS (Apple Silicon / Intel 通用二进制)** 与 **Windows (x64 WebView2)** 原生桌面应用，内置 **40 套日夜精选主题** 与基于 GitHub Releases 的**双轨热更新引擎**

[![Latest Release](https://img.shields.io/github/v/release/Altair-Codes/Monitor?style=flat-square&color=0071e3)](https://github.com/Altair-Codes/Monitor/releases/latest)
[![Platform](https://img.shields.io/badge/Platform-macOS%20Universal%20%7C%20Windows%20x64-1f883d?style=flat-square)](#桌面端安装与下载)
[![Go](https://img.shields.io/badge/Backend-Go%201.26%20%2B%20Gin%20%2B%20SSH-00ADD8?style=flat-square&logo=go&logoColor=white)](#技术栈与架构设计)
[![Vue](https://img.shields.io/badge/Frontend-Vue%203%20%2B%20TypeScript%20%2B%20Vite-42b883?style=flat-square&logo=vuedotjs&logoColor=white)](#技术栈与架构设计)

[界面预览](#-界面预览) · [核心功能](#-核心功能全景) · [技术栈与架构](#-技术栈与架构设计) · [安全设计](#-安全与隐私架构) · [安装下载](#-桌面端安装与下载) · [本地开发](#-本地开发与构建指南)

</div>

---

## 为什么选择 Multi-Server Monitor？

日常同时管理多台云服务器与内网（VPN）主机时，运维人员往往需要在 SSH 客户端、Docker 命令行、FTP 工具、Jenkins 页面、防火墙命令和监控大盘之间反复切换，而传统监控系统又要求在每台服务器部署常驻 Agent 并暴露额外端口。

**Multi-Server Monitor** 将「实时监控 + 容器与镜像治理 + 端口防火墙 + 文件管理 + 双栏 Web SSH + 应用商店 + Jenkins 构建中心」整合在一个原生轻量桌面应用中：

- **零探针（Agentless）**：目标 Linux 服务器无需安装任何 Agent 或开放额外端口，仅凭标准 SSH 即可全维度采集与运维。
- **本机网络直通（Local Bridge）**：所有连接直接从本机网络栈发出，连上公司 VPN 即可直连内网主机，无需公网暴露。
- **极低资源占用（< 100 MB 预算）**：事件驱动架构，窗口最小化/隐藏自动暂停轮询（空闲 0% CPU），SSH 连接池 90 秒自动回收、同类查询请求自动合并防服务器过载。
- **安全与隐私优先**：凭据全链路 `AES-256-GCM` 加密落盘（由 macOS 钥匙串 / Windows DPAPI 托管主密钥）；内置「一键隐藏敏感信息」隐私模式，演示/录屏/截图零泄露。

---

## 📸 界面预览

> 以下截图均来自真实界面渲染（采用完全虚构的脱敏演示数据）。

### 1. 多主机总览大盘 & 40 套日夜精选主题画廊
支持按业务分组归类、卡片网格 / 紧凑列表 / 集群指挥舱三视图、主机拖拽排序、低占用实时内存预算监控，以及内置 **20 套暗夜 + 20 套白日** 共 40 套精选配色主题。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/01-dashboard-light.png" alt="多主机总览大盘（浅色主题）" />
      <br /><sub><b>多主机总览大盘（GitPulse 晨曦浅色）</b>：分组展示 CPU、内存、多磁盘分区与 Docker 概览</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/02-themes-dark.png" alt="40 套日夜精选主题画廊（暗夜主题）" />
      <br /><sub><b>40 套日夜主题画廊（GitPulse 暗夜）</b>：支持明暗筛选、搜索、双色预览与平滑过渡动画</sub>
    </td>
  </tr>
</table>

### 2. 系统与性能监控 & 端口出入站防火墙
实时采集 CPU 动态负载与各逻辑核心（用户态 / 内核态 / IO 等待）载荷矩阵、内存拓扑、全物理数据分区（精确识别 `/syswin` 等独立挂载盘及真实可写占用率）；单次 SSH 极速嗅探监听端口、活跃连接、Docker 容器端口穿透映射与 `firewalld` / `ufw` 防火墙策略管控。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/03-server-metrics.png" alt="单机系统与性能监控" />
      <br /><sub><b>系统与性能监控（Everforest 晨林）</b>：多物理分区真实占用与 8 核实时载荷矩阵</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/06-ports-firewall.png" alt="端口与出入站监控及防火墙策略" />
      <br /><sub><b>端口与出入站 & 防火墙策略</b>：进程/容器穿透关联、Socket 分布与防失联端口规则控制</sub>
    </td>
  </tr>
</table>

### 3. Docker 容器全生命周期 & 镜像血缘回滚与智能清理
容器矩阵/表格双视图与实时 CPU/内存遥测；镜像仓库按真实构建时间线自动标注「当前运行」与「上一版本 · 推荐回滚」，支持容器一键安全还原与「一键清理一周前旧镜像 + 7 天前 Build Cache」。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/04-docker-containers.png" alt="Docker 容器管理矩阵视图" />
      <br /><sub><b>Docker 容器管理</b>：实时遥测、流式日志冻结暂停、终端直连与批量启停</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/05-docker-images.png" alt="Docker 镜像仓库与版本血缘回滚" />
      <br /><sub><b>Docker 镜像仓库</b>：真实 sha256 容器关联、版本血缘回滚标注与智能清理</sub>
    </td>
  </tr>
</table>

### 4. 服务器文件管理 & 双栏 Web SSH 交互终端
文件管理支持多目录工作区记忆、**冻结表头内联文件名与子目录递归搜索**、全列头排序、大文件分片断点续传、批量打包下载及 Office/代码在线预览；Web SSH 终端支持右侧「目录查询与拖拽上传」双栏、缩窄自动换行、离开保活倒计时及跨平台复制粘贴。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/07-file-manager.png" alt="服务器文件管理" />
      <br /><sub><b>服务器文件管理</b>：多工作区标签、表头文件名/含子目录搜索、排序与冻结滚动</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/10-web-ssh-terminal.png" alt="Web SSH 终端双栏工作台" />
      <br /><sub><b>Web SSH 双栏终端（Tokyo Night）</b>：目录实时跟随、拖拽上传、粘贴与后台保活</sub>
    </td>
  </tr>
</table>

### 5. 22 款精选应用商店 & Jenkins CI/CD 构建中心
内置 22 款常用服务模板（含 Docker CE + Compose v2 一键安装），强制 3 步环境预检与双重确认护栏；独立 Jenkins 构建中心与单机页签联动，支持多视图分栏、构建队列取消、执行器实时进度条、参数化触发与增量控制台日志。

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/08-app-store.png" alt="服务器应用商店" />
      <br /><sub><b>服务器应用商店</b>：11 大分类 22 款精选模板、Docker 环境联动与强制双重确认</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/09-jenkins-center.png" alt="Jenkins CI/CD 构建中心" />
      <br /><sub><b>Jenkins CI/CD 构建中心（暗夜）</b>：队列/执行器实时状态、多视图分栏与流式构建日志</sub>
    </td>
  </tr>
</table>

---

## ✨ 核心功能全景

| 模块 | 核心能力 |
| :--- | :--- |
| **多主机总览大盘** | 卡片网格 / 紧凑列表 / 集群指挥舱三视图；业务分组与标签动态归类；主机卡片拖拽排序；低占用事件驱动看板（实时内存监测与一键内存整理）；全局操作审计日志抽屉 |
| **系统与性能监控** | CPU 总使用率、1/5/15 分钟负载、每逻辑核心（用户态/内核态/IO 等待）矩阵；物理内存与 Buffer/Cache 拓扑；全物理/数据分区真实可写占用率（`df -kPT`，兼容 ext4 预留块口径，精准保留 `/syswin`、`/data` 等独立挂载盘） |
| **端口与出入站防火墙** | 单次 SSH 嗅探全部监听端口（公网/回环标识）、入站连接与出站聚合去向、Socket 状态分布；自动穿透关联 Docker 容器名与镜像；支持 `firewalld` / `ufw` 启停（自动校验放行当前 SSH 端口防失联）与出入站端口规则管理 |
| **Docker 容器与编排** | 容器矩阵/表格双视图、实时 CPU/内存遥测、批量启停重启、创建容器与详情巡检；**容器实时日志流**（`docker logs -f` 与容器内挂载日志文件，支持空格键冻结暂停与后台暂存、零轮询看门狗彻底杜绝关闭窗口后的远端进程残留）；`docker exec` 容器终端；Compose 编排栈、数据卷与自定义网络管理 |
| **Docker 镜像治理** | 基于真实 `sha256` 精确关联运行中/已停止容器；同仓库真实时间线版本血缘标注（「当前运行」「上一版本 · 推荐回滚」）；容器一键安全还原至历史镜像；**一键清理一周前旧镜像**（自动保护运行中、7 天内与每仓库回滚版本，按 `docker system df` 真实占用校正释放量，支持同时安全清理 7 天前 Build Cache）；镜像拉取与 `.tar` 导出备份 |
| **服务器文件与附件存储** | 多目录工作区标签记忆、单行快捷目录书签、表头内联**实时文件名过滤 + 服务端全量/含子目录递归搜索**、全列头排序与冻结表头滚动；点击多选与原生拖拽上传、单/多文件打包下载、大文件分片断点续传、权限/属主可视化分配（`chmod`/`chown`）、双重确认安全删除；内置代码/日志/图片/PDF 与 **Office（`.xlsx`/`.xls`/`.docx`/`.doc`）无依赖在线结构化预览**；支持 FastDFS 等海量目录按需展开的「附件存储管理」 |
| **Web SSH 双栏终端** | 基于 `xterm.js` 的 256 色全双工交互终端；右侧可展开/拖拽调节宽度的「当前目录查询与上传」侧栏（自动解析提示符跟随 `cwd`、一键 `cd`、插入路径、拖拽上传）；缩窄默认自动换行；支持切换菜单后台保活（3～30 分钟倒计时自动释放）；完整支持 Windows / macOS `Ctrl+V` / `Ctrl+Shift+V` / `Shift+Insert` / 右键菜单粘贴与有选区 `Ctrl+C` 复制 |
| **服务器应用商店** | 11 大分类共 **22 款精选应用**（Docker CE + Compose v2、Jenkins LTS、Gitea、Portainer CE、MySQL 8、MariaDB 11、PostgreSQL 16、MongoDB 7、ClickHouse 24、Redis 7、Memcached、Nginx、Caddy 2、ZooKeeper 3.9、Kafka 3.8 KRaft、RabbitMQ、Nacos 2、Elasticsearch 8、MinIO、Prometheus、Grafana OSS、Uptime Kuma）；强制 3 步环境预检、脱敏命令预览、口令核验与服务端一次性防重放令牌双重确认 |
| **中间件雷达 & Jenkins** | 自动嗅探宿主机与容器内的数据库、缓存、队列、网关与监控组件；支持 Nginx 配置树查看、`nginx -t` 语法检查与宿主机服务实时日志流；内置 Jenkins CI/CD 全局中心与单机联动面板，支持视图分栏、队列管理、执行器实时进度条、参数化构建与增量日志抽屉 |
| **备份监控与主题体验** | 备份目录定时文件时效分级巡检与手动触发远程备份脚本；内置 **40 套日夜精选主题画廊**（GitPulse、GitHub、IDEA、Dracula、Monokai、Tokyo Night、Everforest、Catppuccin、Nord 等）及跨昼夜椭圆扫过切换动画；顶部「隐藏敏感信息」一键脱敏 IP/路径/仓库域名；全站固定头部与表头滚动布局 |

---

## 🛠 技术栈与架构设计

### 系统架构

```mermaid
flowchart LR
    subgraph Desktop["原生桌面端外壳"]
        MAC["macOS App<br/>Swift + AppKit + WKWebView<br/>(Universal arm64/x86_64)"]
        WIN["Windows App<br/>Go + WebView2 + Win32 API<br/>(无边框深浅色壳)"]
    end

    subgraph Frontend["前端工作台 (Vue 3 SPA)"]
        UI["Vue 3 + TypeScript + Element Plus<br/>Pinia / ECharts / xterm.js<br/>40 套 CSS Token 主题体系"]
    end

    subgraph Core["Go 核心引擎 (monitor-core)"]
        API["Gin HTTP API + Gorilla WebSocket"]
        POOL["SSH 连接池<br/>90s 空闲回收 + DoCoalesced 并发合并"]
        VAULT["AES-256-GCM 凭据加密库<br/>Keychain / Windows DPAPI 主密钥"]
        MODS["采集 / Docker / 端口防火墙 / 文件传输<br/>应用商店 / Jenkins / Office 预览 / 双轨热更新"]
    end

    subgraph Targets["目标 Linux 服务器集群 (免装 Agent)"]
        S1["云服务器 / 内网 VPN 主机<br/>Standard SSH (Port 22)"]
    end

    Desktop --> Frontend
    Frontend <-->|"HTTP + WS (127.0.0.1 本机直通)"| API
    API --> MODS --> POOL
    API --> VAULT
    POOL <-->|"SSH / SFTP / PTY / Stdio Stream"| S1
```

### 技术栈明细

| 层级 | 核心技术与库 | 用途说明 |
| :--- | :--- | :--- |
| **前端框架与状态** | `Vue 3.3` · `TypeScript 5.2` · `Vite 4.5` · `Pinia 2.1` · `Vue Router 4.2` | 单页工作台、多服务器与全局外观/脱敏状态管理、Hash 路由与按需懒加载 |
| **前端 UI 与可视化** | `Element Plus 2.4` · `ECharts 5.4` (`vue-echarts`) · `Axios 1.6` | 表单表格、弹窗抽屉、响应式布局、性能图表与自定义 40 套日夜 CSS 变量主题系统 |
| **Web 交互终端** | `xterm.js 5.3` · `xterm-addon-fit` | 256 色全双工 Web SSH 与容器 `docker exec` 终端、自适应 PTY 尺寸、跨平台剪贴板与右键菜单 |
| **后端核心引擎** | `Go 1.26` · `Gin v1.12` · `gorilla/websocket v1.5.3` · `golang.org/x/crypto/ssh` | 高性能单二进制后端引擎、HTTP/WebSocket 通道、SSH 长连接池（并发合并 + 短 TTL 缓存 + 空闲回收） |
| **资源嵌入与热更新** | Go `embed.FS` + 动态 `web-dist/` 覆盖 + GitHub Releases `manifest.json` | 单文件免部署分发，支持前端秒级热更新（免重启）与核心二进制 SHA-256 校验原子自更新 |
| **文件传输与预览** | Go 标准库 `archive/zip` / `archive/tar` / `encoding/xml` / 流式管道 | 零外部依赖实现大文件分片断点续传、目录流式打包下载，以及 Excel/Word (`.xlsx`/`.xls`/`.docx`/`.doc`) 结构化解析预览 |
| **macOS 桌面外壳** | `Swift` · `AppKit` · `WKWebView` · `CFNetwork` · `Security (Keychain)` | 原生透明标题栏拖窗、Finder 外部文件原生拖放流式上传、系统文件选择器、钥匙串托管主密钥、`lipo` Universal 通用二进制与 `hdiutil` DMG 打包 |
| **Windows 桌面外壳** | `Go 1.24` · `go-webview2` · `Win32 API (user32/dwmapi/uxtheme/psapi/advapi32)` · `Inno Setup` | 原生 Edge WebView2 渲染（无黑窗口）、自定义深浅色无边框窗口、Win32 原生文件对话与原生剪贴板桥接、Windows DPAPI 主密钥加密、`.exe` 安装包与 `.zip` 便携版 |
| **CI/CD 自动化** | `GitHub Actions` (`ci.yml` + `release.yml`) · `Python 3` 公告生成脚本 | Push/PR 自动执行 Go `-race` 测试与三端交叉编译；推送 `v*` 标签自动构建全平台产物、计算 SHA-256 并发布 Release |

---

## 🔐 安全与隐私架构

- **本地凭据加密存储**：主机账号、密码、SSH 私钥以及 Jenkins API Token 均采用 `AES-256-GCM` 逐字段加密持久化至本机应用数据目录（macOS：`~/Library/Application Support/MultiServerMonitor/` + 系统钥匙串托管主密钥；Windows：`%APPDATA%\MultiServerMonitor\` + DPAPI 保护主密钥），绝不写入浏览器 `localStorage`，也不提交代码仓库。
- **跨设备安全迁移**：配置导出与导入采用 `PBKDF2-SHA256 + AES-256-GCM` 用户口令加密，支持导入前差异预览。
- **高危操作多重护栏**：
  - 删除容器/镜像/数据卷/文件/目录强制执行名称或口令双重确认，禁止删除 `/` 及一级系统目录、禁止删除正在被容器引用的镜像与数据卷。
  - 应用商店所有安装均经过环境预检、脱敏命令预览、手动输入 `INSTALL <appId>`、倒计时与服务端一次性令牌防篡改校验。
  - 防火墙开启前自动核验当前 SSH 端口放行，防止误操作导致服务器失联。
- **Shell 参数严格转义与进程防泄漏**：全部远端 SSH 命令参数经单引号安全转义防注入；实时日志流配备零轮询 POSIX `stdin-EOF` 看门狗，关闭窗口立即回收远端追踪进程。
- **一键隐私脱敏模式**：顶部点击「隐藏敏感信息」即可全局遮蔽 IP 地址、主机路径、容器镜像仓库域名与账号信息，方便团队汇报或截图分享。

---

## 📥 桌面端安装与下载

前往 [GitHub Releases 最新版本](https://github.com/Altair-Codes/Monitor/releases/latest) 按系统下载：

### macOS（Apple Silicon M1–M4 / Intel 通用版）
1. 下载 **`Monitor-macos.dmg`**，双击打开并将 `Monitor.app` 拖入「应用程序（`/Applications`）」。
2. 若首次打开遇到未公证应用提示，可在「系统设置 → 隐私与安全性」中点击「仍要打开」，或执行 `xattr -cr /Applications/Monitor.app`。

### Windows（x64）
- **安装版（推荐）**：下载 **`Monitor-Setup-windows-amd64.exe`**，双击按向导安装（自动创建桌面快捷方式，调用系统原生 WebView2 渲染，全程无黑窗口）。
- **绿色便携版**：下载 **`Monitor-windows-amd64.zip`**，解压后双击 `Monitor.exe` 即可运行。

> **关于应用内热更新**：点击软件右上角版本号可随时检查新版本，支持**前端界面秒级热更新**（刷新即生效）与**核心引擎自更新**（自动校验 SHA-256 并热重启）。Release 中的 `frontend-dist.tar.gz`、`monitor-core-*` 与 `manifest.json` 为热更新自动拉取资产，日常安装无需手动下载。

---

## 💻 本地开发与构建指南

### 环境要求
- Go `1.24+`（后端当前基线 `1.26`）
- Node.js `20+` 与 `npm`
- macOS 原生外壳打包需安装 Xcode Command Line Tools（`swiftc`）

### 1. 启动开发模式

```bash
# 1. 准备本地示例配置（servers.json 已被 .gitignore 忽略）
cp backend/configs/servers.example.json backend/configs/servers.json

# 2. 启动 Go 后端核心服务
cd backend
go run ./cmd/server -mode=standalone -port=28800

# 3. 另开终端启动 Vue 3 前端热开发服务器
cd frontend
npm install
npm run dev
```

### 2. 运行测试与编译校验

```bash
# 后端全量单元测试与竞态检测
cd backend
go test -count=1 -race -v ./...

# Windows 原生桌面壳交叉编译校验
cd ../desktop/windows
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...

# 前端生产构建验证
cd ../../frontend
npm run build
```

### 3. 本地打包桌面应用

```bash
# 构建 macOS 通用版 Monitor.app 并安装到 /Applications（--clean 自动清理工作区临时产物）
VERSION=2.2.6 bash desktop/build_dmg.sh --clean

# 在 macOS/Linux 上交叉编译 Windows 桌面端产物（输出至 dist-windows/）
bash scripts/build_windows.sh
```

### 4. GitHub Actions 自动发版

推送语义化版本标签（例如 `git tag -a v2.2.7 -m "release v2.2.7" && git push origin main v2.2.7`）即可触发 `.github/workflows/release.yml`，自动完成：
1. 前端生产构建并打包 `frontend-dist.tar.gz`；
2. macOS 通用二进制（`arm64` + `x86_64`）与 `Monitor-macos.dmg` 构建；
3. Windows 核心二进制、`Monitor-windows-amd64.zip` 与 Inno Setup `Monitor-Setup-windows-amd64.exe` 构建；
4. 自动解析 `CHANGELOG.md` 生成版本公告与 `manifest.json`（含全资产 SHA-256），发布至 GitHub Releases。

---

## 📁 目录结构

```text
Monitor/
├── .github/workflows/          # CI 持续集成与全平台 Release 自动构建流水线
├── docs/screenshots/           # README 脱敏产品界面高清截图
├── backend/                    # Go 核心引擎
│   ├── cmd/
│   │   ├── server/             # 入口（动态 web-dist 热覆盖 + embed.FS 嵌入回退）
│   │   └── deploy/             # 基于环境变量的远程服务端部署工具
│   ├── configs/
│   │   └── servers.example.json
│   └── internal/
│       ├── api/                # Gin REST API 与 WebSocket 路由、安全导入导出
│       ├── appstore/           # 22 款服务器应用商店目录与双重确认流式安装器
│       ├── audit/              # 运维操作审计日志
│       ├── backup/             # 备份目录时效巡检与远端脚本触发
│       ├── collector/          # 单次 SSH 批量系统指标、多核 CPU 与物理磁盘采集
│       ├── config/             # AES-256-GCM 本地凭据保险库（Keychain / DPAPI）
│       ├── detector/           # 中间件/数据库指纹雷达、Nginx 拓扑与端口防火墙嗅探
│       ├── docker/             # 容器/镜像/回滚/智能清理/Build Cache/Compose/日志看门狗
│       ├── jenkins/            # Jenkins API 客户端与实例凭据管理
│       ├── localfs/            # 本机文件选择与安全落盘（桌面端本地桥接）
│       ├── sshpool/            # SSH 长连接池、空闲回收与 DoCoalesced 请求合并
│       ├── storage/            # 服务器文件管理、递归搜索、附件存储与 Office 在线解析
│       ├── terminal/           # Web SSH PTY 全双工 WebSocket 桥接
│       ├── transfer/           # 大文件分片断点续传任务管理器
│       ├── updater/            # GitHub Releases 双轨热更新与 SHA-256 校验引擎
│       └── version/            # 构建版本与平台元信息
├── desktop/
│   ├── main.swift              # macOS Swift/AppKit 原生 WKWebView 外壳、拖放与自更新守护
│   ├── Info.plist
│   ├── build_dmg.sh            # macOS 通用二进制编译与 DMG 打包脚本
│   ├── assets/                 # 应用图标 (.icns / .ico / .png)
│   └── windows/                # Windows Go WebView2 无边框外壳、Win32 剪贴板/对话框与 Inno 安装脚本
├── frontend/                   # Vue 3 + TypeScript + Element Plus + xterm.js 前端工作台
│   └── src/
│       ├── api/                # 统一 REST / WebSocket / 流式下载 API 客户端
│       ├── components/         # 文件管理、附件存储、端口防火墙、应用商店、Jenkins、双栏终端等组件
│       ├── store/              # Pinia 状态（服务器列表、40 套主题与全局脱敏设置）
│       ├── utils/              # 主题预设、终端剪贴板、本地下载/上传、预览格式化、变更日志解析
│       └── views/              # 大盘 Dashboard、单机控制台 ServerDetail、Jenkins 全局中心
├── scripts/
│   ├── build_windows.sh        # Windows 双二进制交叉编译脚本
│   ├── deploy_remote.sh        # 远程服务端打包部署脚本
│   ├── generate_release_notes.py # 自动从 CHANGELOG.md 提取发布说明
│   └── run_local_bridge.sh     # 本地 VPN 中继网关启动脚本
├── CHANGELOG.md                # 全版本详细更新日志
└── README.md
```

---

## 📝 提交规范

本项目 Git 提交遵循 [Conventional Commits](https://www.conventionalcommits.org/) 规范：

- `feat`: 新功能
- `fix`: 问题修复
- `refactor`: 代码重构
- `perf`: 性能优化
- `docs`: 文档与说明更新
- `style`: 样式与视觉调整
- `test`: 测试用例完善
- `chore` / `ci` / `build`: 工程配置、CI 与构建相关
