package appstore

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"monitor-server/internal/audit"
	"monitor-server/internal/config"
	"monitor-server/internal/detector"
	"monitor-server/internal/sshpool"
)

const (
	ticketTTL       = 10 * time.Minute
	maxStoredTasks  = 50
	maxTaskLogBytes = 256 * 1024 // 单任务日志保留上限 256 KB
)

// HostEnvInfo 描述目标服务器容器引擎与系统包管理环境概要
type HostEnvInfo struct {
	DockerInstalled bool   `json:"dockerInstalled"`
	DockerRunning   bool   `json:"dockerRunning"`
	DockerVersion   string `json:"dockerVersion,omitempty"`
	ComposeVersion  string `json:"composeVersion,omitempty"`
	OSName          string `json:"osName,omitempty"`
	PkgManager      string `json:"pkgManager,omitempty"`
}

// CatalogResponse 应用商店目录接口响应体（含宿主机 Docker 运行态）
type CatalogResponse struct {
	Items []CatalogAppStatus `json:"items"`
	Env   HostEnvInfo        `json:"env"`
}

// CatalogAppStatus 描述单款应用在某台服务器上的实时状态
type CatalogAppStatus struct {
	AppTemplate
	Installed          bool                      `json:"installed"`
	InstalledLabel     string                    `json:"installedLabel,omitempty"`
	InstalledInstances []detector.MiddlewareInfo `json:"installedInstances,omitempty"`
}

// PreflightCheck 描述单项安装前环境检查结果
type PreflightCheck struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Status string `json:"status"` // "pass" | "warn" | "error"
	Detail string `json:"detail"`
}

// PreflightResult 描述预检结论、透明命令预览与一次性双重确认票据
type PreflightResult struct {
	AppID              string           `json:"appId"`
	AppName            string           `json:"appName"`
	DeployMode         string           `json:"deployMode"`
	ContainerName      string           `json:"containerName,omitempty"`
	Port               int              `json:"port"`
	SecondaryPort      int              `json:"secondaryPort,omitempty"`
	DataDir            string           `json:"dataDir,omitempty"`
	DownloadSource     string           `json:"downloadSource"`
	CommandPreview     string           `json:"commandPreview"`
	Checks             []PreflightCheck `json:"checks"`
	CanProceed         bool             `json:"canProceed"`
	ConfirmToken       string           `json:"confirmToken,omitempty"`
	ExpectedPhrase     string           `json:"expectedPhrase"`
	ExpiresAt          string           `json:"expiresAt,omitempty"`
	OSName             string           `json:"osName,omitempty"`
	PkgManager         string           `json:"pkgManager,omitempty"`
	DockerReady        bool             `json:"dockerReady"`
	DiskAvailMB        int              `json:"diskAvailMB"`
	MemAvailMB         int              `json:"memAvailMB"`
}

// ExecuteInstallRequest 执行安装请求（必须携带一次性令牌与双重确认标记）
type ExecuteInstallRequest struct {
	InstallRequest
	ConfirmToken    string `json:"confirmToken"`
	ConfirmPhrase   string `json:"confirmPhrase"`
	DoubleConfirmed bool   `json:"doubleConfirmed"`
}

// InstallTaskSnapshot 对外返回的任务状态与增量日志切片
type InstallTaskSnapshot struct {
	ID         string `json:"id"`
	ServerID   string `json:"serverId"`
	ServerName string `json:"serverName"`
	AppID      string `json:"appId"`
	AppName    string `json:"appName"`
	DeployMode string `json:"deployMode"`
	Container  string `json:"containerName,omitempty"`
	Port       int    `json:"port"`
	Status     string `json:"status"` // "running" | "success" | "failed" | "canceled"
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Logs       string `json:"logs"`
	NextOffset int    `json:"nextOffset"`
	Truncated  bool   `json:"truncated,omitempty"`
}

type confirmTicket struct {
	Token          string
	ServerID       string
	AppID          string
	PlanHash       string
	ExpectedPhrase string
	ExpiresAt      time.Time
}

type installTask struct {
	mu         sync.Mutex
	id         string
	serverID   string
	serverName string
	appID      string
	appName    string
	deployMode string
	container  string
	port       int
	status     string
	errMsg     string
	startedAt  time.Time
	finishedAt time.Time
	logs       strings.Builder
	truncated  bool
	secrets    []string
	cancel     context.CancelFunc
}

func (t *installTask) appendLog(chunk string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.secrets {
		if s != "" {
			chunk = strings.ReplaceAll(chunk, s, "******")
		}
	}
	if t.logs.Len() >= maxTaskLogBytes {
		t.truncated = true
		return
	}
	remain := maxTaskLogBytes - t.logs.Len()
	if len(chunk) > remain {
		t.logs.WriteString(chunk[:remain])
		t.truncated = true
		return
	}
	t.logs.WriteString(chunk)
}

func (t *installTask) snapshot(offset int) InstallTaskSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	full := t.logs.String()
	if offset < 0 {
		offset = 0
	}
	if offset > len(full) {
		offset = len(full)
	}
	endTime := t.finishedAt
	if endTime.IsZero() {
		endTime = time.Now()
	}
	finStr := ""
	if !t.finishedAt.IsZero() {
		finStr = t.finishedAt.Format(time.RFC3339)
	}
	return InstallTaskSnapshot{
		ID:         t.id,
		ServerID:   t.serverID,
		ServerName: t.serverName,
		AppID:      t.appID,
		AppName:    t.appName,
		DeployMode: t.deployMode,
		Container:  t.container,
		Port:       t.port,
		Status:     t.status,
		Error:      t.errMsg,
		StartedAt:  t.startedAt.Format(time.RFC3339),
		FinishedAt: finStr,
		DurationMs: endTime.Sub(t.startedAt).Milliseconds(),
		Logs:       full[offset:],
		NextOffset: len(full),
		Truncated:  t.truncated,
	}
}

// Manager 负责应用商店目录匹配、预检、双重确认门禁与 SSH 流式安装生命周期管理
type Manager struct {
	pool     *sshpool.Pool
	detector *detector.Detector
	audit    *audit.AuditManager

	mu      sync.Mutex
	tickets map[string]confirmTicket
	tasks   map[string]*installTask
	order   []string
}

func NewManager(pool *sshpool.Pool, det *detector.Detector, auditMgr *audit.AuditManager) *Manager {
	return &Manager{
		pool:     pool,
		detector: det,
		audit:    auditMgr,
		tickets:  make(map[string]confirmTicket),
		tasks:    make(map[string]*installTask),
	}
}

const hostEnvScript = `echo '===OS==='
if [ -f /etc/os-release ]; then grep -E '^PRETTY_NAME=' /etc/os-release 2>/dev/null || true; fi
echo '===PKG==='
if command -v apt-get >/dev/null 2>&1; then echo apt-get; elif command -v dnf >/dev/null 2>&1; then echo dnf; elif command -v yum >/dev/null 2>&1; then echo yum; else echo none; fi
echo '===DOCKER==='
if command -v docker >/dev/null 2>&1; then
  if docker info >/dev/null 2>&1; then echo running; else echo stopped; fi
else
  echo missing
fi
echo '===DOCKER_VER==='
if command -v docker >/dev/null 2>&1; then docker --version 2>/dev/null || true; fi
echo '===COMPOSE_VER==='
if command -v docker >/dev/null 2>&1; then
  docker compose version --short 2>/dev/null || docker compose version 2>/dev/null || docker-compose --version 2>/dev/null || true
elif command -v docker-compose >/dev/null 2>&1; then
  docker-compose --version 2>/dev/null || true
fi
echo '===END==='`

var reSemverToken = regexp.MustCompile(`v?(\d+\.\d+(?:\.\d+)?)`)

func parseHostEnvOutput(out string) HostEnvInfo {
	sections := make(map[string][]string)
	cur := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "===") && strings.HasSuffix(line, "===") {
			cur = strings.Trim(line, "=")
			sections[cur] = nil
			continue
		}
		if cur != "" {
			sections[cur] = append(sections[cur], line)
		}
	}

	var env HostEnvInfo
	for _, l := range sections["OS"] {
		if strings.HasPrefix(l, "PRETTY_NAME=") {
			env.OSName = strings.Trim(strings.TrimPrefix(l, "PRETTY_NAME="), "\"'")
			break
		}
	}
	if len(sections["PKG"]) > 0 {
		env.PkgManager = strings.TrimSpace(sections["PKG"][0])
	}
	if len(sections["DOCKER"]) > 0 {
		state := strings.TrimSpace(sections["DOCKER"][0])
		env.DockerInstalled = state == "running" || state == "stopped"
		env.DockerRunning = state == "running"
	}
	for _, l := range sections["DOCKER_VER"] {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if m := reSemverToken.FindStringSubmatch(l); len(m) >= 2 {
			env.DockerVersion = m[1]
		} else {
			env.DockerVersion = l
		}
		break
	}
	for _, l := range sections["COMPOSE_VER"] {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if m := reSemverToken.FindStringSubmatch(l); len(m) >= 2 {
			env.ComposeVersion = m[1]
		} else {
			env.ComposeVersion = l
		}
		break
	}
	return env
}

func (m *Manager) detectHostEnv(cfg config.ServerConfig, force bool) HostEnvInfo {
	if m.pool == nil {
		return HostEnvInfo{}
	}
	key := "appstore-env|" + sshpool.ServerCachePrefix(cfg)
	val, err := m.pool.DoCoalesced(key, 15*time.Second, force, func() (any, error) {
		out, err := m.pool.RunCommand(cfg, hostEnvScript, 10*time.Second)
		if err != nil {
			return HostEnvInfo{}, err
		}
		return parseHostEnvOutput(out), nil
	})
	if err != nil {
		return HostEnvInfo{}
	}
	env, _ := val.(HostEnvInfo)
	return env
}

// GetCatalogWithStatus 获取应用商店目录并关联当前服务器已检测到的服务实例与 Docker 环境状态
func (m *Manager) GetCatalogWithStatus(cfg config.ServerConfig, force bool) (*CatalogResponse, error) {
	catalog := GetCatalog()
	var (
		detected []detector.MiddlewareInfo
		env      HostEnvInfo
		wg       sync.WaitGroup
	)
	if m.detector != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if list, err := m.detector.DetectWithOptions(cfg, force); err == nil {
				detected = list
			}
		}()
	}
	if m.pool != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			env = m.detectHostEnv(cfg, force)
		}()
	}
	wg.Wait()

	byType := make(map[string][]detector.MiddlewareInfo)
	for _, mw := range detected {
		t := mw.Type
		if t == "mysql" {
			sigText := strings.ToLower(mw.Image + " " + mw.Process + " " + mw.Version + " " + mw.ContainerName)
			if strings.Contains(sigText, "mariadb") {
				t = "mariadb"
			}
		}
		byType[t] = append(byType[t], mw)
	}

	out := make([]CatalogAppStatus, len(catalog))
	for i, tpl := range catalog {
		if tpl.ID == "docker" {
			installedLabel := ""
			if env.DockerRunning {
				if env.DockerVersion != "" {
					installedLabel = "运行中 · " + env.DockerVersion
				} else {
					installedLabel = "运行中"
				}
			} else if env.DockerInstalled {
				installedLabel = "已安装但未启动"
			}
			out[i] = CatalogAppStatus{
				AppTemplate:    tpl,
				Installed:      env.DockerRunning,
				InstalledLabel: installedLabel,
			}
			continue
		}
		insts := byType[tpl.ID]
		out[i] = CatalogAppStatus{
			AppTemplate:        tpl,
			Installed:          len(insts) > 0,
			InstalledInstances: insts,
		}
	}
	return &CatalogResponse{Items: out, Env: env}, nil
}

func buildPreflightScript(plan *InstallPlan) string {
	dirCheck := plan.DataDir
	if dirCheck == "" {
		dirCheck = "/var/lib"
	}
	var b strings.Builder
	b.WriteString("echo '===OS==='\n")
	b.WriteString("if [ -f /etc/os-release ]; then grep -E '^(PRETTY_NAME|ID|VERSION_ID)=' /etc/os-release 2>/dev/null || true; fi\n")
	b.WriteString("echo '===PKG==='\n")
	b.WriteString("if command -v apt-get >/dev/null 2>&1; then echo apt-get; elif command -v dnf >/dev/null 2>&1; then echo dnf; elif command -v yum >/dev/null 2>&1; then echo yum; else echo none; fi\n")
	b.WriteString("echo '===USER==='\n")
	b.WriteString("id -u 2>/dev/null || echo unknown\n")
	b.WriteString("echo '===DOCKER==='\n")
	b.WriteString("if command -v docker >/dev/null 2>&1; then if docker info >/dev/null 2>&1; then echo running; else echo stopped; fi; else echo missing; fi\n")
	b.WriteString("echo '===CONTAINER==='\n")
	if plan.DeployMode == "docker" && plan.ContainerName != "" {
		b.WriteString(fmt.Sprintf("if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then docker ps -a --filter name=^/%s$ --format '{{.Names}}\t{{.Status}}' 2>/dev/null || true; fi\n", plan.ContainerName))
	}
	b.WriteString("echo '===PORTS==='\n")
	b.WriteString("ss -tln 2>/dev/null || netstat -tln 2>/dev/null || true\n")
	b.WriteString("echo '===DISK==='\n")
	b.WriteString(fmt.Sprintf("CHECK_DIR=%s\n", shellQuote(dirCheck)))
	b.WriteString("while [ ! -e \"$CHECK_DIR\" ] && [ \"$CHECK_DIR\" != \"/\" ]; do CHECK_DIR=$(dirname \"$CHECK_DIR\"); done\n")
	b.WriteString("df -Pm \"$CHECK_DIR\" 2>/dev/null | tail -n 1 || true\n")
	b.WriteString("echo '===MEM==='\n")
	b.WriteString("free -m 2>/dev/null | awk 'NR==2{print $2\" \"$7\" \"$4}' || true\n")
	b.WriteString("echo '===END==='\n")
	return b.String()
}

var reListenPortNum = regexp.MustCompile(`:(\d+)\s`)

func parsePreflightOutput(out string, plan *InstallPlan) PreflightResult {
	sections := make(map[string][]string)
	cur := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "===") && strings.HasSuffix(line, "===") {
			cur = strings.Trim(line, "=")
			sections[cur] = nil
			continue
		}
		if cur != "" {
			sections[cur] = append(sections[cur], line)
		}
	}

	res := PreflightResult{
		AppID:          plan.Template.ID,
		AppName:        plan.Template.Name,
		DeployMode:     plan.DeployMode,
		ContainerName:  plan.ContainerName,
		Port:           plan.Port,
		SecondaryPort:  plan.SecondaryPort,
		DataDir:        plan.DataDir,
		DownloadSource: plan.DownloadSource,
		CommandPreview: plan.PreviewScript,
		ExpectedPhrase: plan.ExpectedPhrase,
		Checks:         make([]PreflightCheck, 0, 6),
		CanProceed:     true,
	}

	// 1. OS 与包管理器
	osName := ""
	osID := ""
	osVer := ""
	for _, l := range sections["OS"] {
		if strings.HasPrefix(l, "PRETTY_NAME=") {
			osName = strings.Trim(strings.TrimPrefix(l, "PRETTY_NAME="), "\"'")
		} else if strings.HasPrefix(l, "ID=") {
			osID = strings.Trim(strings.TrimPrefix(l, "ID="), "\"'")
		} else if strings.HasPrefix(l, "VERSION_ID=") {
			osVer = strings.Trim(strings.TrimPrefix(l, "VERSION_ID="), "\"'")
		}
	}
	res.OSName = osName
	if len(sections["PKG"]) > 0 {
		res.PkgManager = strings.TrimSpace(sections["PKG"][0])
	}
	if plan.DeployMode == "host" {
		uid := ""
		if len(sections["USER"]) > 0 {
			uid = strings.TrimSpace(sections["USER"][0])
		}
		if uid != "" && uid != "0" && uid != "unknown" {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "user_priv",
				Label:  "执行权限提醒",
				Status: "warn",
				Detail: fmt.Sprintf("当前 SSH 用户非 root（UID=%s），宿主机原生安装可能需要 root 或免密 sudo 权限。", uid),
			})
		}
		if res.PkgManager == "" || res.PkgManager == "none" {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "pkg",
				Label:  "包管理器检测",
				Status: "error",
				Detail: "未检测到 apt-get / dnf / yum，无法执行宿主机原生安装，请改用 Docker 部署方式。",
			})
			res.CanProceed = false
		} else {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "pkg",
				Label:  "包管理器检测",
				Status: "pass",
				Detail: fmt.Sprintf("检测到 %s（系统：%s）", res.PkgManager, fallbackText(osName, "Linux")),
			})
			if plan.Template.ID == "jenkins" && (osID == "centos" && strings.HasPrefix(osVer, "7")) {
				res.Checks = append(res.Checks, PreflightCheck{
					Key:    "os_compat",
					Label:  "Jenkins 版本兼容性提醒",
					Status: "warn",
					Detail: "检测到 CentOS 7 系统，官方新版 Jenkins LTS 已要求 JDK 17，宿主机原生安装可能因软件源过旧失败，强烈建议切换为 Docker 容器模式。",
				})
			}
		}
	}

	// 2. Docker 与同名容器检测
	dockerState := "missing"
	if len(sections["DOCKER"]) > 0 {
		dockerState = strings.TrimSpace(sections["DOCKER"][0])
	}
	res.DockerReady = dockerState == "running"
	if plan.Template.NoPort && plan.Template.ID == "docker" {
		switch dockerState {
		case "running":
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker_state",
				Label:  "Docker 当前状态",
				Status: "warn",
				Detail: "检测到 Docker 引擎已在运行中，本次操作将跳过重复下载，仅更新镜像加速配置（如已填写）并校验服务状态。",
			})
		case "stopped":
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker_state",
				Label:  "Docker 当前状态",
				Status: "warn",
				Detail: "检测到 Docker 已安装但服务未启动，本次操作将尝试修复配置并启动 systemd docker 服务。",
			})
		default:
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker_state",
				Label:  "Docker 当前状态",
				Status: "pass",
				Detail: "目标主机尚未安装 Docker，将按所选软件源安装 Docker CE 与 Compose v2。",
			})
		}
	}
	if plan.DeployMode == "docker" {
		switch dockerState {
		case "running":
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker",
				Label:  "Docker 引擎状态",
				Status: "pass",
				Detail: "Docker 已安装且守护进程运行正常。",
			})
		case "stopped":
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker",
				Label:  "Docker 引擎状态",
				Status: "error",
				Detail: "检测到 Docker 已安装但服务未启动，请先启动 Docker 服务后再安装。",
			})
			res.CanProceed = false
		default:
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "docker",
				Label:  "Docker 引擎状态",
				Status: "error",
				Detail: "目标主机尚未安装 Docker，请先安装 Docker 或切换为宿主机原生模式（如应用支持）。",
			})
			res.CanProceed = false
		}

		// 检查同名容器
		containerConflict := ""
		for _, l := range sections["CONTAINER"] {
			l = strings.TrimSpace(l)
			if l != "" {
				containerConflict = l
				break
			}
		}
		if containerConflict != "" {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "container_name",
				Label:  "容器名称冲突检查",
				Status: "error",
				Detail: fmt.Sprintf("目标主机已存在同名容器「%s」（状态：%s），请修改容器名称后再安装。", plan.ContainerName, containerConflict),
			})
			res.CanProceed = false
		} else if res.DockerReady {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    "container_name",
				Label:  "容器名称冲突检查",
				Status: "pass",
				Detail: fmt.Sprintf("容器名称「%s」可用，无同名冲突。", plan.ContainerName),
			})
		}
	}

	// 3. 端口冲突检测
	usedPorts := make(map[int]bool)
	for _, l := range sections["PORTS"] {
		lower := strings.ToLower(l)
		if !strings.Contains(lower, "listen") && !strings.HasPrefix(lower, "tcp") {
			continue
		}
		for _, f := range strings.Fields(l) {
			if m := reListenPortNum.FindStringSubmatch(f + " "); len(m) >= 2 {
				if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
					usedPorts[p] = true
					break
				}
			}
		}
	}
	checkPort := func(key, label string, p int) {
		if p <= 0 {
			return
		}
		if usedPorts[p] {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    key,
				Label:  label,
				Status: "error",
				Detail: fmt.Sprintf("端口 %d 已被其他服务监听，请返回修改端口后重试。", p),
			})
			res.CanProceed = false
		} else {
			res.Checks = append(res.Checks, PreflightCheck{
				Key:    key,
				Label:  label,
				Status: "pass",
				Detail: fmt.Sprintf("端口 %d 当前空闲可用。", p),
			})
		}
	}
	if !plan.Template.NoPort {
		checkPort("port_primary", "主监听端口检测", plan.Port)
		if plan.SecondaryPort > 0 {
			checkPort("port_secondary", "辅助监听端口检测", plan.SecondaryPort)
		}
	}

	// 4. 磁盘可用空间
	if len(sections["DISK"]) > 0 {
		fields := strings.Fields(sections["DISK"][0])
		if len(fields) >= 4 {
			if availMB, err := strconv.Atoi(fields[3]); err == nil {
				res.DiskAvailMB = availMB
				if availMB < plan.Template.MinDiskMB {
					res.Checks = append(res.Checks, PreflightCheck{
						Key:    "disk",
						Label:  "磁盘可用空间",
						Status: "warn",
						Detail: fmt.Sprintf("当前挂载点剩余 %d MB，低于推荐值 %d MB，安装或运行后可能空间紧张。", availMB, plan.Template.MinDiskMB),
					})
				} else {
					res.Checks = append(res.Checks, PreflightCheck{
						Key:    "disk",
						Label:  "磁盘可用空间",
						Status: "pass",
						Detail: fmt.Sprintf("目标目录挂载点剩余空间 %d MB（%.2f GB），满足推荐要求。", availMB, float64(availMB)/1024.0),
					})
				}
			}
		}
	}

	// 5. 可用内存
	if len(sections["MEM"]) > 0 {
		fields := strings.Fields(sections["MEM"][0])
		availIdx := 1
		if len(fields) >= 2 {
			if fields[availIdx] == "" && len(fields) >= 3 {
				availIdx = 2
			}
			if availMB, err := strconv.Atoi(fields[availIdx]); err == nil {
				res.MemAvailMB = availMB
				if availMB < plan.Template.MinMemMB {
					res.Checks = append(res.Checks, PreflightCheck{
						Key:    "memory",
						Label:  "可用物理内存",
						Status: "warn",
						Detail: fmt.Sprintf("当前可用内存约 %d MB，低于推荐值 %d MB，启动后建议关注负载。", availMB, plan.Template.MinMemMB),
					})
				} else {
					res.Checks = append(res.Checks, PreflightCheck{
						Key:    "memory",
						Label:  "可用物理内存",
						Status: "pass",
						Detail: fmt.Sprintf("当前可用内存约 %d MB，满足运行需求。", availMB),
					})
				}
			}
		}
	}

	return res
}

func fallbackText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func randomHexToken(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// Preflight 执行目标主机环境预检，并在无阻塞错误时签发一次性双重确认令牌
func (m *Manager) Preflight(cfg config.ServerConfig, req InstallRequest) (*PreflightResult, error) {
	plan, err := ValidateAndBuildInstallPlan(cfg.Port, req)
	if err != nil {
		return nil, err
	}
	out, err := m.pool.RunCommand(cfg, buildPreflightScript(plan), 12*time.Second)
	if err != nil {
		return nil, fmt.Errorf("执行安装前环境预检失败: %w", err)
	}
	res := parsePreflightOutput(out, plan)
	if res.CanProceed {
		tok, err := randomHexToken(24)
		if err != nil {
			return nil, fmt.Errorf("生成确认令牌失败: %w", err)
		}
		exp := time.Now().Add(ticketTTL)
		m.mu.Lock()
		m.pruneExpiredTicketsLocked(time.Now())
		m.tickets[tok] = confirmTicket{
			Token:          tok,
			ServerID:       cfg.ID,
			AppID:          plan.Template.ID,
			PlanHash:       plan.PlanHash,
			ExpectedPhrase: plan.ExpectedPhrase,
			ExpiresAt:      exp,
		}
		m.mu.Unlock()
		res.ConfirmToken = tok
		res.ExpiresAt = exp.Format(time.RFC3339)
	}
	return &res, nil
}

func (m *Manager) pruneExpiredTicketsLocked(now time.Time) {
	for k, tk := range m.tickets {
		if now.After(tk.ExpiresAt) {
			delete(m.tickets, k)
		}
	}
}

// StartInstall 校验双重确认令牌、口令与参数哈希后启动异步 SSH 流式安装任务
func (m *Manager) StartInstall(cfg config.ServerConfig, req ExecuteInstallRequest) (*InstallTaskSnapshot, error) {
	if !req.DoubleConfirmed {
		return nil, errors.New("未完成双重确认，服务端拒绝执行下载安装操作")
	}
	token := strings.TrimSpace(req.ConfirmToken)
	if token == "" {
		return nil, errors.New("缺少预检确认令牌，请先完成环境预检")
	}
	plan, err := ValidateAndBuildInstallPlan(cfg.Port, req.InstallRequest)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.pruneExpiredTicketsLocked(time.Now())
	ticket, ok := m.tickets[token]
	if !ok {
		m.mu.Unlock()
		return nil, errors.New("确认令牌无效、已过期或已被使用，请重新执行环境预检")
	}
	if ticket.ServerID != cfg.ID || ticket.AppID != plan.Template.ID || ticket.PlanHash != plan.PlanHash {
		m.mu.Unlock()
		return nil, errors.New("安装参数与预检时不一致，请重新执行环境预检并确认")
	}
	if strings.TrimSpace(req.ConfirmPhrase) != ticket.ExpectedPhrase {
		m.mu.Unlock()
		return nil, fmt.Errorf("确认口令不正确，请输入「%s」", ticket.ExpectedPhrase)
	}
	// 一次性消费防重放
	delete(m.tickets, token)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	taskID := fmt.Sprintf("appinst-%d", time.Now().UnixNano())
	task := &installTask{
		id:         taskID,
		serverID:   cfg.ID,
		serverName: cfg.Name,
		appID:      plan.Template.ID,
		appName:    plan.Template.Name,
		deployMode: plan.DeployMode,
		container:  plan.ContainerName,
		port:       plan.Port,
		status:     "running",
		startedAt:  time.Now(),
		secrets:    plan.SecretsToMask,
		cancel:     cancel,
	}
	m.tasks[taskID] = task
	m.order = append([]string{taskID}, m.order...)
	for len(m.order) > maxStoredTasks {
		oldID := m.order[len(m.order)-1]
		m.order = m.order[:len(m.order)-1]
		delete(m.tasks, oldID)
	}
	m.mu.Unlock()

	task.appendLog(fmt.Sprintf("=== 开始在 [%s] (%s) 安装 %s ===\n", cfg.Name, cfg.Host, plan.Template.Name))
	if plan.Port > 0 {
		task.appendLog(fmt.Sprintf("部署方式: %s | 端口: %d | 下载源: %s\n\n", plan.DeployMode, plan.Port, plan.DownloadSource))
	} else {
		task.appendLog(fmt.Sprintf("部署方式: %s | 下载源: %s\n\n", plan.DeployMode, plan.DownloadSource))
	}

	go m.runInstallTask(ctx, task, cfg, plan)

	snap := task.snapshot(0)
	return &snap, nil
}

func (m *Manager) runInstallTask(ctx context.Context, task *installTask, cfg config.ServerConfig, plan *InstallPlan) {
	defer task.cancel()

	wrapped := sshpool.WrapStreamCommand("", plan.ExecScript)
	stream, err := m.pool.StartManagedStream(ctx, cfg, wrapped)
	if err != nil {
		task.appendLog(fmt.Sprintf("\n[错误] 启动远程安装流失败: %v\n", err))
		m.finishTask(task, cfg, plan, "failed", err.Error())
		return
	}
	defer stream.Close()

	var wg sync.WaitGroup
	copyStream := func(r io.Reader) {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			n, rErr := r.Read(buf)
			if n > 0 {
				task.appendLog(string(buf[:n]))
			}
			if rErr != nil {
				break
			}
		}
	}
	wg.Add(2)
	go copyStream(stream.Stdout())
	go copyStream(stream.Stderr())
	wg.Wait()

	waitErr := stream.Wait()
	if ctx.Err() == context.Canceled {
		task.appendLog("\n[已中止] 用户已取消安装任务，已终止远端安装进程。\n")
		m.finishTask(task, cfg, plan, "canceled", "用户取消安装")
		return
	}
	if waitErr != nil {
		task.appendLog(fmt.Sprintf("\n[失败] 远程安装执行异常退出: %v\n", waitErr))
		m.finishTask(task, cfg, plan, "failed", waitErr.Error())
		return
	}
	task.appendLog("\n=== 安装流程已成功结束 ===\n")
	m.finishTask(task, cfg, plan, "success", "")
}

func (m *Manager) finishTask(task *installTask, cfg config.ServerConfig, plan *InstallPlan, status, errMsg string) {
	task.mu.Lock()
	task.status = status
	task.errMsg = errMsg
	task.finishedAt = time.Now()
	dur := task.finishedAt.Sub(task.startedAt)
	target := fmt.Sprintf("%s (%s:%d)", plan.Template.Name, plan.DeployMode, plan.Port)
	if plan.Port == 0 {
		target = fmt.Sprintf("%s (%s)", plan.Template.Name, plan.DeployMode)
	}
	task.mu.Unlock()

	if m.audit != nil {
		auditStatus := "failed"
		if status == "success" {
			auditStatus = "success"
		}
		m.audit.Record(
			cfg.ID,
			cfg.Name,
			"appstore_install",
			target,
			"web-console",
			auditStatus,
			dur,
			plan.PreviewScript,
			errMsg,
		)
	}
}

// GetTask 返回指定安装任务的当前状态与从 offset 起的增量日志
func (m *Manager) GetTask(serverID, taskID string, offset int) (*InstallTaskSnapshot, error) {
	m.mu.Lock()
	task, ok := m.tasks[strings.TrimSpace(taskID)]
	m.mu.Unlock()
	if !ok || (serverID != "" && task.serverID != serverID) {
		return nil, errors.New("安装任务不存在")
	}
	snap := task.snapshot(offset)
	return &snap, nil
}

// ListServerTasks 返回指定服务器最近的安装任务摘要
func (m *Manager) ListServerTasks(serverID string) []InstallTaskSnapshot {
	m.mu.Lock()
	list := make([]*installTask, 0)
	for _, id := range m.order {
		if t, ok := m.tasks[id]; ok && t.serverID == serverID {
			list = append(list, t)
		}
	}
	m.mu.Unlock()

	sort.Slice(list, func(i, j int) bool {
		return list[i].startedAt.After(list[j].startedAt)
	})
	out := make([]InstallTaskSnapshot, 0, len(list))
	for _, t := range list {
		out = append(out, t.snapshot(0))
	}
	return out
}

// CancelTask 取消进行中的安装任务并立即终止远端进程
func (m *Manager) CancelTask(serverID, taskID string) error {
	m.mu.Lock()
	task, ok := m.tasks[strings.TrimSpace(taskID)]
	m.mu.Unlock()
	if !ok || (serverID != "" && task.serverID != serverID) {
		return errors.New("安装任务不存在")
	}
	task.mu.Lock()
	if task.status != "running" {
		task.mu.Unlock()
		return errors.New("任务已结束，无需取消")
	}
	cancel := task.cancel
	task.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// ReadJenkinsInitialPassword 安全读取 Jenkins 初始管理员解锁密码（严格限定白名单路径）
func (m *Manager) ReadJenkinsInitialPassword(cfg config.ServerConfig, deployMode, containerName string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(deployMode))
	var cmd string
	if mode == "host" {
		cmd = "cat /var/lib/jenkins/secrets/initialAdminPassword 2>/dev/null || true"
	} else {
		name := strings.TrimSpace(containerName)
		if name == "" {
			name = "jenkins"
		}
		if !reContainerName.MatchString(name) {
			return "", errors.New("容器名称格式非法")
		}
		cmd = fmt.Sprintf("docker exec %s cat /var/jenkins_home/secrets/initialAdminPassword 2>/dev/null || true", shellQuote(name))
	}
	out, err := m.pool.RunCommand(cfg, cmd, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("读取 Jenkins 初始密码失败: %w", err)
	}
	pw := strings.TrimSpace(out)
	if pw == "" {
		return "", errors.New("暂未找到 initialAdminPassword（可能 Jenkins 仍在启动初始化中，或已完成初次解锁）")
	}
	return pw, nil
}
