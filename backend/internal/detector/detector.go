package detector

import (
	"bufio"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

type MiddlewareInfo struct {
	ID            string `json:"id"`
	Type          string `json:"type"`          // "mysql", "redis", "postgresql", "rabbitmq", "elasticsearch", "kafka", "nacos", "nginx", "mongodb", "minio", "sqlserver", "clickhouse", "rocketmq", "memcached"
	Name          string `json:"name"`          // "MySQL", "Redis", "PostgreSQL", "RabbitMQ", "Elasticsearch", "Kafka", "Nacos", "Nginx", "MongoDB", "MinIO", "SQL Server", "ClickHouse", "RocketMQ"
	Category      string `json:"category"`      // "关系型数据库", "键值缓存", "消息队列", "搜索引擎", "网关与注册中心", "对象存储", "NoSQL 数据库", "分析型数据库"
	Port          int    `json:"port"`          // 主要端口
	Ports         string `json:"ports"`         // 全部暴露端口, 如 "3306", "5672/15672"
	BindAddress   string `json:"bindAddress"`   // "0.0.0.0", "127.0.0.1", "::"
	IsPublic      bool   `json:"isPublic"`      // 是否外网/局域网暴露
	DeployMode    string `json:"deployMode"`    // "docker" or "host"
	Source        string `json:"source,omitempty"`     // "baota" 表示宝塔面板安装部署的托管服务
	InstallDir    string `json:"installDir,omitempty"` // 安装/运行目录（如 /www/server/nginx）
	ContainerID   string `json:"containerId,omitempty"`
	ContainerName string `json:"containerName,omitempty"`
	Image         string `json:"image,omitempty"`
	PID           string `json:"pid,omitempty"`
	Process       string `json:"process,omitempty"`
	Version       string `json:"version,omitempty"`
	Status        string `json:"status"` // "running"
}

type ServiceSignature struct {
	Type        string
	Name        string
	Category    string
	DefaultPort int
	KnownPorts  []int
	ProcessKeys []string
	ImageKeys   []string
}

var Signatures = []ServiceSignature{
	{
		Type:        "mysql",
		Name:        "MySQL / MariaDB",
		Category:    "关系型数据库",
		DefaultPort: 3306,
		KnownPorts:  []int{3306, 33060, 33061},
		ProcessKeys: []string{"mysqld", "mariadbd"},
		ImageKeys:   []string{"mysql", "mariadb", "percona"},
	},
	{
		Type:        "postgresql",
		Name:        "PostgreSQL",
		Category:    "关系型数据库",
		DefaultPort: 5432,
		KnownPorts:  []int{5432, 5433},
		ProcessKeys: []string{"postgres"},
		ImageKeys:   []string{"postgres", "pgsql", "timescale"},
	},
	{
		Type:        "redis",
		Name:        "Redis",
		Category:    "键值缓存",
		DefaultPort: 6379,
		KnownPorts:  []int{6379, 6380, 26379},
		ProcessKeys: []string{"redis-server", "redis-sentinel"},
		ImageKeys:   []string{"redis", "keydb"},
	},
	{
		Type:        "rabbitmq",
		Name:        "RabbitMQ",
		Category:    "消息队列",
		DefaultPort: 5672,
		KnownPorts:  []int{5672, 15672, 25672, 5671},
		ProcessKeys: []string{"beam.smp", "rabbitmq"},
		ImageKeys:   []string{"rabbitmq"},
	},
	{
		Type:        "elasticsearch",
		Name:        "Elasticsearch",
		Category:    "搜索引擎",
		DefaultPort: 9200,
		KnownPorts:  []int{9200, 9300},
		ProcessKeys: []string{"elasticsearch"},
		ImageKeys:   []string{"elasticsearch", "opensearch"},
	},
	{
		Type:        "kafka",
		Name:        "Kafka",
		Category:    "消息队列",
		DefaultPort: 9092,
		KnownPorts:  []int{9092, 9093},
		ProcessKeys: []string{"kafka"},
		ImageKeys:   []string{"kafka"},
	},
	{
		Type:        "rocketmq",
		Name:        "RocketMQ",
		Category:    "消息队列",
		DefaultPort: 9876,
		KnownPorts:  []int{9876, 10911, 10909},
		ProcessKeys: []string{"mqnamesrv", "mqbroker", "rocketmq"},
		ImageKeys:   []string{"rocketmq"},
	},
	{
		Type:        "mongodb",
		Name:        "MongoDB",
		Category:    "NoSQL 数据库",
		DefaultPort: 27017,
		KnownPorts:  []int{27017, 27018},
		ProcessKeys: []string{"mongod"},
		ImageKeys:   []string{"mongo", "mongodb"},
	},
	{
		Type:        "nacos",
		Name:        "Nacos",
		Category:    "网关与注册中心",
		DefaultPort: 8848,
		KnownPorts:  []int{8848, 9848, 9849},
		ProcessKeys: []string{"nacos"},
		ImageKeys:   []string{"nacos"},
	},
	{
		Type:        "zookeeper",
		Name:        "ZooKeeper",
		Category:    "协调与注册中心",
		DefaultPort: 2181,
		KnownPorts:  []int{2181, 2888, 3888},
		ProcessKeys: []string{"zookeeper"},
		ImageKeys:   []string{"zookeeper"},
	},
	{
		Type:        "nginx",
		Name:        "Nginx / OpenResty",
		Category:    "Web 与反向代理",
		DefaultPort: 80,
		KnownPorts:  []int{80, 443, 8080, 8443},
		ProcessKeys: []string{"nginx", "openresty", "tengine"},
		ImageKeys:   []string{"nginx", "openresty", "tengine"},
	},
	{
		Type:        "minio",
		Name:        "MinIO",
		Category:    "对象存储",
		DefaultPort: 9000,
		KnownPorts:  []int{9000, 9001},
		ProcessKeys: []string{"minio"},
		ImageKeys:   []string{"minio"},
	},
	{
		Type:        "clickhouse",
		Name:        "ClickHouse",
		Category:    "分析型数据库",
		DefaultPort: 8123,
		KnownPorts:  []int{8123, 9000, 9004},
		ProcessKeys: []string{"clickhouse-server"},
		ImageKeys:   []string{"clickhouse"},
	},
	{
		Type:        "sqlserver",
		Name:        "SQL Server (MSSQL)",
		Category:    "关系型数据库",
		DefaultPort: 1433,
		KnownPorts:  []int{1433},
		ProcessKeys: []string{"sqlservr"},
		ImageKeys:   []string{"mssql", "sqlserver"},
	},
	{
		Type:        "memcached",
		Name:        "Memcached",
		Category:    "键值缓存",
		DefaultPort: 11211,
		KnownPorts:  []int{11211},
		ProcessKeys: []string{"memcached"},
		ImageKeys:   []string{"memcached"},
	},
	{
		Type:        "jenkins",
		Name:        "Jenkins",
		Category:    "CI/CD 与构建",
		DefaultPort: 8080,
		KnownPorts:  []int{8080, 8081, 50000},
		ProcessKeys: []string{"jenkins.war", "jenkins"},
		ImageKeys:   []string{"jenkins"},
	},
	{
		Type:        "gitea",
		Name:        "Gitea",
		Category:    "CI/CD 与构建",
		DefaultPort: 3000,
		KnownPorts:  []int{3000, 2222},
		ProcessKeys: []string{"gitea"},
		ImageKeys:   []string{"gitea"},
	},
	{
		Type:        "portainer",
		Name:        "Portainer",
		Category:    "容器管理",
		DefaultPort: 9443,
		KnownPorts:  []int{9443, 9000},
		ProcessKeys: []string{"portainer"},
		ImageKeys:   []string{"portainer"},
	},
	{
		Type:        "caddy",
		Name:        "Caddy",
		Category:    "Web 与反向代理",
		DefaultPort: 80,
		KnownPorts:  []int{80, 443},
		ProcessKeys: []string{"caddy"},
		ImageKeys:   []string{"caddy"},
	},
	{
		Type:        "prometheus",
		Name:        "Prometheus",
		Category:    "监控与可观测",
		DefaultPort: 9090,
		KnownPorts:  []int{9090},
		ProcessKeys: []string{"prometheus"},
		ImageKeys:   []string{"prometheus"},
	},
	{
		Type:        "grafana",
		Name:        "Grafana",
		Category:    "监控与可观测",
		DefaultPort: 3000,
		KnownPorts:  []int{3000},
		ProcessKeys: []string{"grafana-server", "grafana"},
		ImageKeys:   []string{"grafana"},
	},
	{
		Type:        "uptime-kuma",
		Name:        "Uptime Kuma",
		Category:    "监控与可观测",
		DefaultPort: 3001,
		KnownPorts:  []int{3001},
		ProcessKeys: []string{"uptime-kuma"},
		ImageKeys:   []string{"uptime-kuma"},
	},
}

type Detector struct {
	pool *sshpool.Pool
}

func NewDetector(pool *sshpool.Pool) *Detector {
	return &Detector{pool: pool}
}

// 单次执行的极速嗅探脚本，汇聚端口监听、Docker 容器、关键进程（兼容系统原生及宝塔 /www/server 路径）
const detectBatchScript = `
echo "===PORTS==="
ss -tulpn 2>/dev/null || netstat -tulpn 2>/dev/null
echo "===DOCKER==="
if command -v docker >/dev/null 2>&1; then
  docker ps --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Ports}}\t{{.Status}}' 2>/dev/null
fi
echo "===PROCS==="
PROCS_OUT=$(ps -eww -o pid,comm,args 2>/dev/null | grep -E "(mysqld|mariadbd|postgres|redis-server|mongod|elasticsearch|beam\.smp|rabbitmq|kafka|rocketmq|mqnamesrv|mqbroker|nacos|zookeeper|nginx|openresty|tengine|memcached|minio|sqlservr|clickhouse|jenkins|gitea|portainer|caddy|prometheus|grafana|/www/server/)" | grep -vE "(grep|BT-Panel|BT-Task|/www/server/panel/pyenv)" 2>/dev/null || true)
printf '%s\n' "$PROCS_OUT"
echo "===PROC_EXES==="
printf '%s\n' "$PROCS_OUT" | awk '{print $1}' | grep -E '^[0-9]+$' | head -n 80 | while IFS= read -r p; do
  exe=$(readlink -f "/proc/$p/exe" 2>/dev/null || true)
  if [ -n "$exe" ]; then
    printf '%s\t%s\n' "$p" "$exe"
  fi
done
echo "===BAOTA_BINS==="
for b in /www/server/nginx/sbin/nginx /www/server/openresty/nginx/sbin/nginx /www/server/mysql/bin/mysqld /www/server/redis/src/redis-server /www/server/pgsql/bin/postgres /www/server/mongodb/bin/mongod /www/server/memcached/bin/memcached; do
  if [ -x "$b" ]; then
    echo "$b"
  fi
done
echo "===VERSIONS==="
if [ -x /www/server/nginx/sbin/nginx ]; then /www/server/nginx/sbin/nginx -v 2>&1; elif [ -x /www/server/openresty/nginx/sbin/nginx ]; then /www/server/openresty/nginx/sbin/nginx -v 2>&1; elif command -v nginx >/dev/null 2>&1; then nginx -v 2>&1; fi || true
if [ -x /www/server/mysql/bin/mysqld ]; then /www/server/mysql/bin/mysqld -V 2>/dev/null; elif command -v mysql >/dev/null 2>&1; then mysql -V 2>/dev/null; fi || true
if [ -x /www/server/redis/src/redis-server ]; then /www/server/redis/src/redis-server -v 2>/dev/null; elif command -v redis-server >/dev/null 2>&1; then redis-server -v 2>/dev/null; fi || true
if [ -x /www/server/pgsql/bin/postgres ]; then /www/server/pgsql/bin/postgres -V 2>/dev/null; elif command -v psql >/dev/null 2>&1; then psql -V 2>/dev/null; fi || true
if [ -x /www/server/mongodb/bin/mongod ]; then /www/server/mongodb/bin/mongod --version 2>/dev/null | head -n 1; elif command -v mongod >/dev/null 2>&1; then mongod --version 2>/dev/null | head -n 1; fi || true
if command -v jenkins >/dev/null 2>&1; then echo "jenkins version: $(jenkins --version 2>/dev/null | head -n 1)"; elif [ -f /var/lib/jenkins/config.xml ]; then jv=$(sed -n 's:.*<version>\([^<]*\)</version>.*:\1:p' /var/lib/jenkins/config.xml 2>/dev/null | head -n 1); [ -n "$jv" ] && echo "jenkins version: $jv"; fi || true
echo "===END==="
`

type ListeningPort struct {
	Proto       string
	BindIP      string
	Port        int
	PID         string
	AllPIDs     []string
	ProcessName string
	IsPublic    bool
}

type DockerContainerInfo struct {
	ID     string
	Name   string
	Image  string
	Ports  string
	Status string
}

func (d *Detector) Detect(cfg config.ServerConfig) ([]MiddlewareInfo, error) {
	return d.DetectWithOptions(cfg, false)
}

func (d *Detector) DetectWithOptions(cfg config.ServerConfig, force bool) ([]MiddlewareInfo, error) {
	key := "middlewares|" + sshpool.ServerCachePrefix(cfg)
	val, err := d.pool.DoCoalesced(key, 15*time.Second, force, func() (any, error) {
		out, err := d.pool.RunCommand(cfg, detectBatchScript, 10*time.Second)
		if err != nil {
			return nil, fmt.Errorf("执行中间件雷达嗅探失败: %w", err)
		}
		return ParseDetectOutput(out), nil
	})
	if err != nil {
		return nil, err
	}
	list, _ := val.([]MiddlewareInfo)
	return list, nil
}

// ParseDetectOutput 解析一次嗅探脚本输出并识别 Docker / 宿主机 / 宝塔托管服务
func ParseDetectOutput(out string) []MiddlewareInfo {
	sections := parseSections(out)
	listeningPorts := parseListeningPorts(sections["PORTS"])
	dockerContainers := parseDockerContainers(sections["DOCKER"])
	pidCmdMap := parseProcessCommands(sections["PROCS"])
	pidExeMap := parseProcExes(sections["PROC_EXES"])
	versions := parseVersions(sections["VERSIONS"])

	results := make([]MiddlewareInfo, 0)
	matchedKeys := make(map[string]bool) // 防止重复识别同一个服务

	// 1. 优先扫描 Docker 容器指纹 (容器运行模式)
	dockerMatchedServices := make(map[string]bool) // 记录已由 Docker 承载的中间件类型
	dockerClaimedPorts := make(map[int]bool)

	for _, c := range dockerContainers {
		for _, sig := range Signatures {
			matched := false
			lowerImg := strings.ToLower(c.Image)
			lowerName := strings.ToLower(c.Name)

			for _, imgKey := range sig.ImageKeys {
				if strings.Contains(lowerImg, imgKey) || strings.Contains(lowerName, imgKey) {
					matched = true
					break
				}
			}

			if matched {
				key := fmt.Sprintf("%s-docker-%s", sig.Type, c.ID)
				if matchedKeys[key] {
					continue
				}
				matchedKeys[key] = true
				dockerMatchedServices[sig.Type] = true

				for _, hp := range extractAllHostPorts(c.Ports) {
					dockerClaimedPorts[hp] = true
				}

				port := sig.DefaultPort
				bindAddr := "0.0.0.0"
				isPublic := false
				displayPorts := c.Ports
				if displayPorts == "" {
					displayPorts = strconv.Itoa(port)
				} else {
					if strings.Contains(displayPorts, "0.0.0.0") || strings.Contains(displayPorts, ":::") {
						isPublic = true
					}
					// 尝试提取实际映射的主机端口
					port = extractFirstHostPort(c.Ports, sig.DefaultPort)
				}

				item := MiddlewareInfo{
					ID:            fmt.Sprintf("mw-%s-%s", sig.Type, c.ID[:min(len(c.ID), 12)]),
					Type:          sig.Type,
					Name:          sig.Name,
					Category:      sig.Category,
					Port:          port,
					Ports:         displayPorts,
					BindAddress:   bindAddr,
					IsPublic:      isPublic,
					DeployMode:    "docker",
					ContainerID:   c.ID,
					ContainerName: c.Name,
					Image:         c.Image,
					Version:       extractImageVersion(c.Image),
					Status:        "running",
				}
				results = append(results, item)
			}
		}
	}

	// 2. 扫描宿主机监听端口 (物理/宿主机守护进程运行模式)
	// 仅追踪宿主机 Nginx 索引，避免与 Docker Nginx 混并或因 append 扩容导致指针失效
	hostNginxIdx := -1

	for _, lp := range listeningPorts {
		pids := collectLPIDs(lp)
		lowerProc := strings.ToLower(lp.ProcessName)
		cmdLine := firstNonEmptyCmd(pids, pidCmdMap)
		exePath := firstNonEmptyCmd(pids, pidExeMap)
		lowerCmd := strings.ToLower(cmdLine)
		lowerExe := strings.ToLower(exePath)
		serviceSource, installDir := resolveServiceSource(pids, pidCmdMap, pidExeMap)

		// 过滤 Docker 端口转发代理进程与监控采集器 (如 postgres_export, node_exporter)
		if strings.Contains(lowerProc, "docker") || strings.Contains(lowerProc, "export") || lowerProc == "alertmanager" {
			continue
		}

		// 如果同一个宿主机进程 PID 已经存在卡片（例如 RabbitMQ 监听了 5672, 15672, 25672），则直接聚合端口
		var existingPIDIdx = -1
		if lp.PID != "" && lp.PID != "0" {
			for i := range results {
				if results[i].DeployMode == "host" && results[i].PID == lp.PID {
					existingPIDIdx = i
					break
				}
			}
		}
		if existingPIDIdx != -1 {
			appendUniquePort(&results[existingPIDIdx], lp.Port, lp.IsPublic)
			if results[existingPIDIdx].Source == "" && serviceSource != "" {
				results[existingPIDIdx].Source = serviceSource
				results[existingPIDIdx].InstallDir = installDir
			}
			continue
		}

		// Nginx / OpenResty / Tengine（含宝塔 Nginx/OpenResty）统一聚合为一个宿主机卡片并收集所有开放端口
		isNginxProc := isNginxSignature(lowerProc, lowerCmd, lowerExe)
		if isNginxProc {
			bestPID := lp.PID
			if serviceSource == "" {
				// 当 worker process 改写 argv 且读不到其自身 cmdline/exe 时，回查主/其他 nginx 进程补全宝塔来源与 master PID
				if fallbackSrc, fallbackDir, fallbackPID := findNginxProcessFallback(pidCmdMap, pidExeMap); fallbackSrc != "" {
					serviceSource = fallbackSrc
					installDir = fallbackDir
					if fallbackPID != "" {
						bestPID = fallbackPID
					}
				}
			}

			if hostNginxIdx == -1 {
				matchedKeys["nginx-host"] = true
				procLabel := lp.ProcessName
				if procLabel == "" {
					procLabel = "nginx"
				}
				if bestPID == "" {
					bestPID = firstPID(pids)
				}
				item := MiddlewareInfo{
					ID:          "mw-nginx-host",
					Type:        "nginx",
					Name:        "Nginx / OpenResty",
					Category:    "Web 与反向代理",
					Port:        lp.Port,
					Ports:       strconv.Itoa(lp.Port),
					BindAddress: lp.BindIP,
					IsPublic:    lp.IsPublic,
					DeployMode:  "host",
					Source:      serviceSource,
					InstallDir:  installDir,
					PID:         bestPID,
					Process:     procLabel,
					Version:     versions["nginx"],
					Status:      "running",
				}
				results = append(results, item)
				hostNginxIdx = len(results) - 1
			} else {
				appendUniquePort(&results[hostNginxIdx], lp.Port, lp.IsPublic)
				if results[hostNginxIdx].Source == "" && serviceSource != "" {
					results[hostNginxIdx].Source = serviceSource
					results[hostNginxIdx].InstallDir = installDir
				}
			}
			continue
		}

		for _, sig := range Signatures {
			if sig.Type == "nginx" {
				continue // nginx 已在上方聚合处理
			}

			procMatched := matchesAnyProcess(lowerProc, sig.ProcessKeys) ||
				matchesAnyProcess(lowerCmd, sig.ProcessKeys) ||
				matchesAnyProcess(lowerExe, sig.ProcessKeys)

			// 如果该类型已经在 Docker 容器中找到了，并且宿主机无独立专属进程名，则避免重复生成卡片
			if dockerMatchedServices[sig.Type] && !procMatched {
				continue
			}

			portMatched := false
			for _, kp := range sig.KnownPorts {
				if lp.Port == kp {
					portMatched = true
					break
				}
			}

			// 非专属通用端口必须进程名严格匹配，避免端口误判
			isGenericPort := lp.Port == 80 || lp.Port == 443 || lp.Port == 3000 || lp.Port == 3001 || lp.Port == 8080 || lp.Port == 8081 || lp.Port == 9000 || lp.Port == 9001 || lp.Port == 9090 || lp.Port == 9093 || lp.Port == 9095 || lp.Port == 9443 || lp.Port == 50000
			if isGenericPort && !procMatched {
				continue
			}

			if procMatched || (portMatched && !isGenericPort) {
				// 同一宿主机服务若仅监听在多个地址（IPv4+IPv6）但无 PID（非 root ss），按 sig.Type+Port 去重并合并
				key := fmt.Sprintf("%s-host-%d", sig.Type, lp.Port)
				if matchedKeys[key] {
					continue
				}
				matchedKeys[key] = true

				ver := versions[sig.Type]
				procLabel := lp.ProcessName
				if procLabel == "" && len(sig.ProcessKeys) > 0 {
					procLabel = sig.ProcessKeys[0]
				}
				bestPID := lp.PID
				if bestPID == "" {
					bestPID = firstPID(pids)
				}
				cardInstallDir := installDir
				if cardInstallDir == "" && sig.Type == "jenkins" {
					cardInstallDir = extractJenkinsHomeDir(cmdLine)
				}

				item := MiddlewareInfo{
					ID:          fmt.Sprintf("mw-%s-%d", sig.Type, lp.Port),
					Type:        sig.Type,
					Name:        sig.Name,
					Category:    sig.Category,
					Port:        lp.Port,
					Ports:       strconv.Itoa(lp.Port),
					BindAddress: lp.BindIP,
					IsPublic:    lp.IsPublic,
					DeployMode:  "host",
					Source:      serviceSource,
					InstallDir:  cardInstallDir,
					PID:         bestPID,
					Process:     procLabel,
					Version:     ver,
					Status:      "running",
				}
				results = append(results, item)
			}
		}
	}

	// 3. PROCS + PROC_EXES 兜底识别：解决非 root ss 无 PID 信息、IPv6/特殊端口或仅启动进程未被 PORTS 捕获的漏检问题
	allProcPIDs := sortedPIDs(pidCmdMap, pidExeMap)

	// 3.1 宿主机 Nginx / OpenResty / Tengine 进程兜底与宝塔属性回填
	var fallbackNginxPID, fallbackNginxCmd, fallbackNginxSrc, fallbackNginxDir string
	for _, pid := range allProcPIDs {
		cmdLine := pidCmdMap[pid]
		exePath := pidExeMap[pid]
		if !isNginxSignature("", strings.ToLower(cmdLine), strings.ToLower(exePath)) {
			continue
		}
		src, dir := resolveServiceSource([]string{pid}, pidCmdMap, pidExeMap)
		if fallbackNginxPID == "" || (fallbackNginxSrc == "" && src != "") || strings.Contains(cmdLine, "master process") {
			fallbackNginxPID = pid
			fallbackNginxCmd = cmdLine
			if src != "" {
				fallbackNginxSrc = src
				fallbackNginxDir = dir
			}
		}
	}
	if fallbackNginxPID != "" {
		if hostNginxIdx != -1 {
			if results[hostNginxIdx].Source == "" && fallbackNginxSrc != "" {
				results[hostNginxIdx].Source = fallbackNginxSrc
				results[hostNginxIdx].InstallDir = fallbackNginxDir
			}
			if results[hostNginxIdx].PID == "" {
				results[hostNginxIdx].PID = fallbackNginxPID
			}
		} else {
			matchedPorts, bindIP, isPub := findUnclaimedPorts(listeningPorts, dockerClaimedPorts, []int{80, 443, 888, 8080, 8443})
			primaryPort := 80
			portsText := "80"
			if len(matchedPorts) > 0 {
				primaryPort = matchedPorts[0]
				portsText = joinInts(matchedPorts)
			}
			procName := "nginx"
			if strings.Contains(strings.ToLower(fallbackNginxCmd), "openresty") {
				procName = "openresty"
			}
			results = append(results, MiddlewareInfo{
				ID:          "mw-nginx-host",
				Type:        "nginx",
				Name:        "Nginx / OpenResty",
				Category:    "Web 与反向代理",
				Port:        primaryPort,
				Ports:       portsText,
				BindAddress: bindIP,
				IsPublic:    isPub,
				DeployMode:  "host",
				Source:      fallbackNginxSrc,
				InstallDir:  fallbackNginxDir,
				PID:         fallbackNginxPID,
				Process:     procName,
				Version:     versions["nginx"],
				Status:      "running",
			})
			hostNginxIdx = len(results) - 1
		}
	}

	// 3.2 其他宝塔宿主机服务进程兜底识别（MySQL/MariaDB, Redis, PostgreSQL, MongoDB, Memcached 等）及宿主机 Jenkins 兜底识别
	for _, sig := range Signatures {
		if sig.Type == "nginx" {
			continue
		}
		var procPID, procCmd, procSrc, procDir string
		for _, pid := range allProcPIDs {
			cmdLine := pidCmdMap[pid]
			lowerCmd := strings.ToLower(cmdLine)
			lowerExe := strings.ToLower(pidExeMap[pid])
			if matchesAnyProcess(lowerCmd, sig.ProcessKeys) || matchesAnyProcess(lowerExe, sig.ProcessKeys) {
				if sig.Type == "jenkins" && (strings.Contains(lowerCmd, "docker") || strings.Contains(lowerCmd, "containerd")) {
					continue
				}
				src, dir := resolveServiceSource([]string{pid}, pidCmdMap, pidExeMap)
				if dir == "" && sig.Type == "jenkins" {
					dir = extractJenkinsHomeDir(cmdLine)
				}
				if procPID == "" || (procSrc == "" && src != "") || (procDir == "" && dir != "") {
					procPID = pid
					procCmd = cmdLine
					if src != "" {
						procSrc = src
					}
					if dir != "" {
						procDir = dir
					}
				}
			}
		}
		if procPID == "" {
			continue
		}

		hasHostCard := false
		for i := range results {
			if results[i].DeployMode == "host" && results[i].Type == sig.Type {
				hasHostCard = true
				if results[i].Source == "" && procSrc != "" {
					results[i].Source = procSrc
				}
				if results[i].InstallDir == "" && procDir != "" {
					results[i].InstallDir = procDir
				}
				if results[i].PID == "" {
					results[i].PID = procPID
				}
			}
		}

		// 对确认来自宝塔面板(/www/server/)的服务，或未在 Docker 中匹配且明确为宿主机 jenkins 进程时做兜底建卡
		allowJenkinsFallback := sig.Type == "jenkins" && !dockerMatchedServices["jenkins"] &&
			(strings.Contains(strings.ToLower(procCmd), "jenkins.war") ||
				strings.Contains(strings.ToLower(procCmd), "/jenkins") ||
				strings.HasPrefix(strings.ToLower(strings.TrimSpace(procCmd)), "jenkins"))
		if !hasHostCard && (procSrc == "baota" || allowJenkinsFallback) {
			candPorts := sig.KnownPorts
			primaryPort := sig.DefaultPort
			if sig.Type == "jenkins" {
				if hp := extractJenkinsHTTPPort(procCmd); hp > 0 {
					primaryPort = hp
					candPorts = append([]int{hp}, candPorts...)
				}
			}
			matchedPorts, bindIP, isPub := findUnclaimedPorts(listeningPorts, dockerClaimedPorts, candPorts)
			portsText := strconv.Itoa(primaryPort)
			if len(matchedPorts) > 0 {
				primaryPort = matchedPorts[0]
				portsText = joinInts(matchedPorts)
			}
			procLabel := sig.ProcessKeys[0]
			if sig.Type == "jenkins" {
				procLabel = "jenkins"
			}
			results = append(results, MiddlewareInfo{
				ID:          fmt.Sprintf("mw-%s-%d", sig.Type, primaryPort),
				Type:        sig.Type,
				Name:        sig.Name,
				Category:    sig.Category,
				Port:        primaryPort,
				Ports:       portsText,
				BindAddress: bindIP,
				IsPublic:    isPub,
				DeployMode:  "host",
				Source:      procSrc,
				InstallDir:  procDir,
				PID:         procPID,
				Process:     procLabel,
				Version:     versions[sig.Type],
				Status:      "running",
			})
		}
	}

	// 按类别排序增强展示秩序感
	sort.Slice(results, func(i, j int) bool {
		if results[i].Category != results[j].Category {
			return results[i].Category < results[j].Category
		}
		return results[i].Name < results[j].Name
	})

	return results
}

func matchesAnyProcess(proc string, keys []string) bool {
	if proc == "" {
		return false
	}
	for _, k := range keys {
		if strings.Contains(proc, k) {
			return true
		}
	}
	return false
}

func parseSections(out string) map[string][]string {
	sections := make(map[string][]string)
	var currentSection string

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "===") && strings.HasSuffix(line, "===") {
			currentSection = strings.Trim(line, "=")
			sections[currentSection] = make([]string, 0)
			continue
		}
		if currentSection != "" {
			sections[currentSection] = append(sections[currentSection], line)
		}
	}
	return sections
}

var (
	reSSPort  = regexp.MustCompile(`^(.+):(\d+)$`)
	reSSUser  = regexp.MustCompile(`users:\(\("([^"]+)",pid=(\d+)`)
	reSSPID   = regexp.MustCompile(`pid=(\d+)`)
	reNetstat = regexp.MustCompile(`(\d+)/([^\s]+)`)
)

func parseListeningPorts(lines []string) []ListeningPort {
	ports := make([]ListeningPort, 0)
	seen := make(map[string]bool)

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Netid") || strings.HasPrefix(line, "Active") || strings.HasPrefix(line, "Proto") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}

		proto := strings.ToLower(fields[0])
		if !strings.HasPrefix(proto, "tcp") && !strings.HasPrefix(proto, "udp") {
			continue
		}

		var localAddr, pid, proc string
		var allPIDs []string
		for _, f := range fields {
			if strings.Contains(f, ":") && !strings.HasPrefix(f, "users:") {
				if m := reSSPort.FindStringSubmatch(f); len(m) == 3 {
					if _, convErr := strconv.Atoi(m[2]); convErr == nil {
						localAddr = f
						break
					}
				}
			}
		}

		if localAddr == "" {
			continue
		}

		// 匹配进程信息（users:(...) 可能包含多个工作进程与主进程 PID，收集全部以防漏掉 master）
		if userMatches := reSSUser.FindAllStringSubmatch(line, -1); len(userMatches) > 0 {
			proc = userMatches[0][1]
			pid = userMatches[0][2]
			pidSet := make(map[string]bool)
			for _, m := range userMatches {
				if len(m) >= 3 && !pidSet[m[2]] {
					pidSet[m[2]] = true
					allPIDs = append(allPIDs, m[2])
				}
			}
			for _, pm := range reSSPID.FindAllStringSubmatch(line, -1) {
				if len(pm) >= 2 && !pidSet[pm[1]] {
					pidSet[pm[1]] = true
					allPIDs = append(allPIDs, pm[1])
				}
			}
		} else if nsMatches := reNetstat.FindStringSubmatch(line); len(nsMatches) >= 3 {
			pid = nsMatches[1]
			proc = nsMatches[2]
			allPIDs = []string{pid}
		}

		portMatches := reSSPort.FindStringSubmatch(localAddr)
		if len(portMatches) < 3 {
			continue
		}
		portNum, _ := strconv.Atoi(portMatches[2])
		if portNum <= 0 {
			continue
		}

		bindIP := portMatches[1]
		bindIP = strings.Trim(bindIP, "[]")
		if idx := strings.Index(bindIP, "%"); idx != -1 {
			bindIP = bindIP[:idx]
		}
		if bindIP == "" {
			bindIP = "0.0.0.0"
		}

		isPublic := bindIP == "0.0.0.0" || bindIP == "::" || bindIP == "*"
		if ip := net.ParseIP(bindIP); ip != nil && !ip.IsLoopback() {
			isPublic = true
		}

		key := fmt.Sprintf("%s-%d-%s", proto, portNum, pid)
		if seen[key] {
			continue
		}
		seen[key] = true

		ports = append(ports, ListeningPort{
			Proto:       proto,
			BindIP:      bindIP,
			Port:        portNum,
			PID:         pid,
			AllPIDs:     allPIDs,
			ProcessName: proc,
			IsPublic:    isPublic,
		})
	}
	return ports
}

func parseDockerContainers(lines []string) []DockerContainerInfo {
	list := make([]DockerContainerInfo, 0)
	for _, l := range lines {
		parts := strings.Split(l, "\t")
		if len(parts) >= 3 {
			id := parts[0]
			name := parts[1]
			image := parts[2]
			ports := ""
			status := ""
			if len(parts) >= 4 {
				ports = parts[3]
			}
			if len(parts) >= 5 {
				status = parts[4]
			}
			list = append(list, DockerContainerInfo{
				ID:     id,
				Name:   name,
				Image:  image,
				Ports:  ports,
				Status: status,
			})
		}
	}
	return list
}

func parseProcessCommands(lines []string) map[string]string {
	m := make(map[string]string, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid := strings.TrimSpace(fields[0])
		if pid == "" {
			continue
		}
		// ps -eo pid,comm,args -> 保留 comm + 完整 args 方便识别路径与可执行文件
		m[pid] = strings.Join(fields[1:], " ")
	}
	return m
}

func detectServiceSource(cmdLine string) (source string, installDir string) {
	if cmdLine == "" {
		return "", ""
	}
	const btPrefix = "/www/server/"
	idx := strings.Index(cmdLine, btPrefix)
	if idx < 0 {
		return "", ""
	}
	rest := cmdLine[idx+len(btPrefix):]
	segEnd := strings.IndexAny(rest, "/ \t")
	if segEnd <= 0 {
		if rest != "" {
			return "baota", btPrefix + rest
		}
		return "baota", btPrefix
	}
	return "baota", btPrefix + rest[:segEnd]
}

func parseProcExes(lines []string) map[string]string {
	m := make(map[string]string, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		pid := strings.TrimSpace(parts[0])
		exe := strings.TrimSpace(parts[1])
		if pid != "" && exe != "" {
			m[pid] = exe
		}
	}
	return m
}

func collectLPIDs(lp ListeningPort) []string {
	if len(lp.AllPIDs) > 0 {
		return lp.AllPIDs
	}
	if lp.PID != "" {
		return []string{lp.PID}
	}
	return nil
}

func firstNonEmptyCmd(pids []string, m map[string]string) string {
	for _, p := range pids {
		if v := m[p]; v != "" {
			return v
		}
	}
	return ""
}

func firstPID(pids []string) string {
	if len(pids) > 0 {
		return pids[0]
	}
	return ""
}

func resolveServiceSource(pids []string, pidCmdMap, pidExeMap map[string]string) (string, string) {
	for _, p := range pids {
		if src, dir := detectServiceSource(pidExeMap[p]); src != "" {
			return src, dir
		}
		if src, dir := detectServiceSource(pidCmdMap[p]); src != "" {
			return src, dir
		}
	}
	return "", ""
}

func isNginxSignature(lowerProc, lowerCmd, lowerExe string) bool {
	return lowerProc == "nginx" || lowerProc == "openresty" || lowerProc == "tengine" ||
		strings.Contains(lowerCmd, "/nginx") || strings.Contains(lowerCmd, "/openresty") || strings.Contains(lowerCmd, "/tengine") ||
		strings.Contains(lowerCmd, "nginx:") ||
		strings.Contains(lowerExe, "/nginx") || strings.Contains(lowerExe, "/openresty")
}

func findNginxProcessFallback(pidCmdMap, pidExeMap map[string]string) (src, dir, pid string) {
	for _, p := range sortedPIDs(pidCmdMap, pidExeMap) {
		cmdLine := pidCmdMap[p]
		exePath := pidExeMap[p]
		if !isNginxSignature("", strings.ToLower(cmdLine), strings.ToLower(exePath)) {
			continue
		}
		s, d := resolveServiceSource([]string{p}, pidCmdMap, pidExeMap)
		if s != "" {
			if strings.Contains(cmdLine, "master process") || pid == "" {
				src, dir, pid = s, d, p
				if strings.Contains(cmdLine, "master process") {
					return
				}
			}
		}
	}
	return
}

func appendUniquePort(item *MiddlewareInfo, port int, isPublic bool) {
	portStr := strconv.Itoa(port)
	existing := strings.Split(item.Ports, ",")
	found := false
	for _, e := range existing {
		if strings.TrimSpace(e) == portStr {
			found = true
			break
		}
	}
	if !found {
		if item.Ports == "" {
			item.Ports = portStr
		} else {
			item.Ports += ", " + portStr
		}
	}
	if isPublic {
		item.IsPublic = true
	}
}

func sortedPIDs(pidCmdMap, pidExeMap map[string]string) []string {
	seen := make(map[string]bool)
	pids := make([]string, 0, len(pidCmdMap)+len(pidExeMap))
	for p := range pidCmdMap {
		if !seen[p] {
			seen[p] = true
			pids = append(pids, p)
		}
	}
	for p := range pidExeMap {
		if !seen[p] {
			seen[p] = true
			pids = append(pids, p)
		}
	}
	sort.Slice(pids, func(i, j int) bool {
		ni, ei := strconv.Atoi(pids[i])
		nj, ej := strconv.Atoi(pids[j])
		if ei == nil && ej == nil {
			return ni < nj
		}
		return pids[i] < pids[j]
	})
	return pids
}

func findUnclaimedPorts(listeningPorts []ListeningPort, dockerClaimedPorts map[int]bool, candidatePorts []int) ([]int, string, bool) {
	candSet := make(map[int]bool, len(candidatePorts))
	for _, p := range candidatePorts {
		candSet[p] = true
	}
	var ports []int
	seenPort := make(map[int]bool)
	bindIP := "0.0.0.0"
	isPublic := false
	for _, lp := range listeningPorts {
		if lp.ProcessName != "" || dockerClaimedPorts[lp.Port] || !candSet[lp.Port] {
			continue
		}
		if !seenPort[lp.Port] {
			seenPort[lp.Port] = true
			ports = append(ports, lp.Port)
			bindIP = lp.BindIP
		}
		if lp.IsPublic {
			isPublic = true
		}
	}
	return ports, bindIP, isPublic
}

func joinInts(nums []int) string {
	parts := make([]string, 0, len(nums))
	for _, n := range nums {
		parts = append(parts, strconv.Itoa(n))
	}
	return strings.Join(parts, ", ")
}

func extractAllHostPorts(portStr string) []int {
	re := regexp.MustCompile(`(?::|\b)(\d+)->`)
	all := re.FindAllStringSubmatch(portStr, -1)
	res := make([]int, 0, len(all))
	for _, m := range all {
		if len(m) >= 2 {
			if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
				res = append(res, p)
			}
		}
	}
	return res
}

func parseVersions(lines []string) map[string]string {
	v := make(map[string]string)
	for _, l := range lines {
		l = strings.TrimSpace(l)
		lower := strings.ToLower(l)
		if strings.Contains(lower, "mysql") || strings.Contains(lower, "mariadb") || strings.Contains(l, "Distrib") {
			if _, ok := v["mysql"]; !ok {
				v["mysql"] = l
			}
		} else if strings.Contains(l, "Redis server v=") {
			if _, ok := v["redis"]; !ok {
				v["redis"] = l
			}
		} else if strings.Contains(lower, "psql") || strings.Contains(lower, "postgres") {
			if _, ok := v["postgresql"]; !ok {
				v["postgresql"] = l
			}
		} else if strings.Contains(l, "nginx version:") {
			if _, ok := v["nginx"]; !ok {
				v["nginx"] = strings.TrimPrefix(l, "nginx version: ")
			}
		} else if strings.Contains(lower, "db version v") {
			if _, ok := v["mongodb"]; !ok {
				v["mongodb"] = l
			}
		} else if strings.HasPrefix(lower, "jenkins version:") {
			if _, ok := v["jenkins"]; !ok {
				ver := strings.TrimSpace(l[len("jenkins version:"):])
				if ver != "" {
					v["jenkins"] = ver
				}
			}
		}
	}
	return v
}

var (
	reJenkinsHome     = regexp.MustCompile(`(?:-DJENKINS_HOME=|--webroot=)([^\s"']+)`)
	reJenkinsWar      = regexp.MustCompile(`(/[^\s"']*jenkins\.war)`)
	reJenkinsHTTPPort = regexp.MustCompile(`--httpPort=(\d{1,5})`)
)

func extractJenkinsHomeDir(cmdLine string) string {
	if cmdLine == "" {
		return ""
	}
	if m := reJenkinsHome.FindStringSubmatch(cmdLine); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	if m := reJenkinsWar.FindStringSubmatch(cmdLine); len(m) >= 2 {
		warPath := strings.TrimSpace(m[1])
		if idx := strings.LastIndex(warPath, "/"); idx > 0 {
			return warPath[:idx]
		}
	}
	return ""
}

func extractJenkinsHTTPPort(cmdLine string) int {
	if m := reJenkinsHTTPPort.FindStringSubmatch(cmdLine); len(m) >= 2 {
		if p, err := strconv.Atoi(m[1]); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return 0
}

func extractFirstHostPort(portStr string, defaultPort int) int {
	re := regexp.MustCompile(`(?::|\b)(\d+)->`)
	matches := re.FindStringSubmatch(portStr)
	if len(matches) >= 2 {
		p, err := strconv.Atoi(matches[1])
		if err == nil && p > 0 {
			return p
		}
	}
	return defaultPort
}

func extractImageVersion(image string) string {
	if idx := strings.LastIndex(image, ":"); idx != -1 {
		return image[idx+1:]
	}
	return "latest"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
