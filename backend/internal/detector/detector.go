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
		ProcessKeys: []string{"nginx", "openresty"},
		ImageKeys:   []string{"nginx", "openresty"},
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
ps -eo pid,comm,args 2>/dev/null | grep -E "(mysqld|mariadbd|postgres|redis-server|mongod|elasticsearch|beam\.smp|rabbitmq|kafka|rocketmq|mqnamesrv|mqbroker|nacos|zookeeper|nginx|openresty|memcached|minio|sqlservr|clickhouse|/www/server/)" | grep -vE "(grep|/www/server/panel/)" 2>/dev/null || true
echo "===VERSIONS==="
if command -v mysql >/dev/null 2>&1; then mysql -V 2>/dev/null; elif [ -x /www/server/mysql/bin/mysqld ]; then /www/server/mysql/bin/mysqld -V 2>/dev/null; fi || true
if command -v redis-server >/dev/null 2>&1; then redis-server -v 2>/dev/null; elif [ -x /www/server/redis/src/redis-server ]; then /www/server/redis/src/redis-server -v 2>/dev/null; fi || true
if command -v psql >/dev/null 2>&1; then psql -V 2>/dev/null; elif [ -x /www/server/pgsql/bin/postgres ]; then /www/server/pgsql/bin/postgres -V 2>/dev/null; fi || true
if command -v nginx >/dev/null 2>&1; then nginx -v 2>&1; elif [ -x /www/server/nginx/sbin/nginx ]; then /www/server/nginx/sbin/nginx -v 2>&1; elif [ -x /www/server/openresty/nginx/sbin/nginx ]; then /www/server/openresty/nginx/sbin/nginx -v 2>&1; fi || true
if command -v mongod >/dev/null 2>&1; then mongod --version 2>/dev/null | head -n 1; elif [ -x /www/server/mongodb/bin/mongod ]; then /www/server/mongodb/bin/mongod --version 2>/dev/null | head -n 1; fi || true
echo "===END==="
`

type ListeningPort struct {
	Proto       string
	BindIP      string
	Port        int
	PID         string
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
	out, err := d.pool.RunCommand(cfg, detectBatchScript, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("执行中间件雷达嗅探失败: %w", err)
	}
	return ParseDetectOutput(out), nil
}

// ParseDetectOutput 解析一次嗅探脚本输出并识别 Docker / 宿主机 / 宝塔托管服务
func ParseDetectOutput(out string) []MiddlewareInfo {
	sections := parseSections(out)
	listeningPorts := parseListeningPorts(sections["PORTS"])
	dockerContainers := parseDockerContainers(sections["DOCKER"])
	pidCmdMap := parseProcessCommands(sections["PROCS"])
	versions := parseVersions(sections["VERSIONS"])

	results := make([]MiddlewareInfo, 0)
	matchedKeys := make(map[string]bool) // 防止重复识别同一个服务

	// 1. 优先扫描 Docker 容器指纹 (容器运行模式)
	dockerMatchedServices := make(map[string]bool) // 记录已由 Docker 承载的中间件类型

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
	// 针对 Nginx 等多端口服务，支持聚合端口显示
	var nginxItem *MiddlewareInfo
	for i := range results {
		if results[i].Type == "nginx" {
			nginxItem = &results[i]
			break
		}
	}

	for _, lp := range listeningPorts {
		lowerProc := strings.ToLower(lp.ProcessName)
		cmdLine := pidCmdMap[lp.PID]
		lowerCmd := strings.ToLower(cmdLine)
		serviceSource, installDir := detectServiceSource(cmdLine)

		// 过滤 Docker 端口转发代理进程与监控采集器 (如 postgres_export, node_exporter)
		if strings.Contains(lowerProc, "docker") || strings.Contains(lowerProc, "export") || lowerProc == "alertmanager" || lowerProc == "prometheus" {
			continue
		}

		// 如果同一个宿主机进程 PID 已经存在卡片（例如 RabbitMQ 监听了 5672, 15672, 25672），则直接聚合端口
		var existingPIDItem *MiddlewareInfo
		for i := range results {
			if results[i].DeployMode == "host" && results[i].PID == lp.PID && lp.PID != "" && lp.PID != "0" {
				existingPIDItem = &results[i]
				break
			}
		}
		if existingPIDItem != nil {
			portStr := strconv.Itoa(lp.Port)
			if !strings.Contains(existingPIDItem.Ports, portStr) {
				existingPIDItem.Ports += ", " + portStr
			}
			if lp.IsPublic {
				existingPIDItem.IsPublic = true
			}
			if existingPIDItem.Source == "" && serviceSource != "" {
				existingPIDItem.Source = serviceSource
				existingPIDItem.InstallDir = installDir
			}
			continue
		}

		// Nginx / OpenResty（含宝塔 Nginx/OpenResty）统一聚合为一个卡片并收集所有开放端口
		isNginxProc := lowerProc == "nginx" || lowerProc == "openresty" ||
			strings.Contains(lowerCmd, "/nginx") || strings.Contains(lowerCmd, "/openresty")
		if isNginxProc {
			if nginxItem == nil {
				matchedKeys["nginx-host"] = true
				procLabel := lp.ProcessName
				if procLabel == "" {
					procLabel = "nginx"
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
					PID:         lp.PID,
					Process:     procLabel,
					Version:     versions["nginx"],
					Status:      "running",
				}
				results = append(results, item)
				nginxItem = &results[len(results)-1]
			} else {
				portStr := strconv.Itoa(lp.Port)
				if !strings.Contains(nginxItem.Ports, portStr) {
					nginxItem.Ports += ", " + portStr
				}
				if lp.IsPublic {
					nginxItem.IsPublic = true
				}
				if nginxItem.Source == "" && serviceSource != "" {
					nginxItem.Source = serviceSource
					nginxItem.InstallDir = installDir
				}
			}
			continue
		}

		for _, sig := range Signatures {
			if sig.Type == "nginx" {
				continue // nginx 已在上方聚合处理
			}

			procMatched := matchesAnyProcess(lowerProc, sig.ProcessKeys) || matchesAnyProcess(lowerCmd, sig.ProcessKeys)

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
			isGenericPort := lp.Port == 8080 || lp.Port == 9000 || lp.Port == 9001 || lp.Port == 9093 || lp.Port == 9095
			if isGenericPort && !procMatched {
				continue
			}

			if procMatched || (portMatched && !isGenericPort) {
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
					InstallDir:  installDir,
					PID:         lp.PID,
					Process:     procLabel,
					Version:     ver,
					Status:      "running",
				}
				results = append(results, item)
			}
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
	reSSPort = regexp.MustCompile(`(?:\*|::|0\.0\.0\.0|127\.0\.0\.1|\[::\]|(?:\d{1,3}\.){3}\d{1,3}):(\d+)`)
	reSSUser = regexp.MustCompile(`users:\(\("([^"]+)",pid=(\d+)`)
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
		for _, f := range fields {
			if strings.Contains(f, ":") && reSSPort.MatchString(f) && localAddr == "" {
				localAddr = f
			}
		}

		if localAddr == "" {
			continue
		}

		// 匹配进程信息
		if userMatches := reSSUser.FindStringSubmatch(line); len(userMatches) >= 3 {
			proc = userMatches[1]
			pid = userMatches[2]
		} else if nsMatches := reNetstat.FindStringSubmatch(line); len(nsMatches) >= 3 {
			pid = nsMatches[1]
			proc = nsMatches[2]
		}

		portMatches := reSSPort.FindStringSubmatch(localAddr)
		if len(portMatches) < 2 {
			continue
		}
		portNum, _ := strconv.Atoi(portMatches[1])
		if portNum <= 0 {
			continue
		}

		bindIP := "0.0.0.0"
		if idx := strings.LastIndex(localAddr, ":"); idx != -1 {
			bindIP = localAddr[:idx]
		}
		bindIP = strings.Trim(bindIP, "[]")

		isPublic := bindIP == "0.0.0.0" || bindIP == "::" || bindIP == "*" || bindIP == ""
		if ip := net.ParseIP(bindIP); ip != nil && !ip.IsLoopback() {
			isPublic = true
		}

		key := fmt.Sprintf("%s-%d", proto, portNum)
		if seen[key] {
			continue
		}
		seen[key] = true

		ports = append(ports, ListeningPort{
			Proto:       proto,
			BindIP:      bindIP,
			Port:        portNum,
			PID:         pid,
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
		}
	}
	return v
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
