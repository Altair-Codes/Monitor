package detector

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/sshpool"
)

// PortOverviewReport 汇总单台服务器当前监听端口、活跃连接（入站/出站）、连接状态及本机防火墙策略
type PortOverviewReport struct {
	CollectedAt     string              `json:"collectedAt"`
	ToolUsed        string              `json:"toolUsed"`
	Summary         PortSummaryStats    `json:"summary"`
	ListeningPorts  []ListeningPortItem `json:"listeningPorts"`
	Connections     []SocketConnItem    `json:"connections"`
	OutboundTargets []OutboundTargetAgg `json:"outboundTargets"`
	StateCounts     []ConnStateCount    `json:"stateCounts"`
	Firewall        FirewallSnapshot    `json:"firewall"`
}

// PortSummaryStats 顶部核心端口与出入站计数
type PortSummaryStats struct {
	ListeningTotal        int  `json:"listeningTotal"`
	PublicListening       int  `json:"publicListening"`
	LoopbackListening     int  `json:"loopbackListening"`
	DockerMappedListening int  `json:"dockerMappedListening"`
	ActiveEstablished     int  `json:"activeEstablished"`
	InboundCount          int  `json:"inboundCount"`
	OutboundCount         int  `json:"outboundCount"`
	OutboundTargetCount   int  `json:"outboundTargetCount"`
	TimeWaitCount         int  `json:"timeWaitCount"`
	CloseWaitCount        int  `json:"closeWaitCount"`
	ConnectionsTruncated  bool `json:"connectionsTruncated"`
}

// ListeningPortItem 描述一个本地监听端口及其进程/容器/防火墙放行状态
type ListeningPortItem struct {
	Protocol         string `json:"protocol"`
	ProtoFamily      string `json:"protoFamily"` // "tcp" | "udp"
	BindAddress      string `json:"bindAddress"`
	Port             int    `json:"port"`
	PID              string `json:"pid,omitempty"`
	ProcessName      string `json:"processName,omitempty"`
	ProcessCommand   string `json:"processCommand,omitempty"`
	ServiceHint      string `json:"serviceHint,omitempty"`
	ContainerID      string `json:"containerId,omitempty"`
	ContainerName    string `json:"containerName,omitempty"`
	Image            string `json:"image,omitempty"`
	Exposure         string `json:"exposure"`       // "public" | "loopback"
	FirewallStatus   string `json:"firewallStatus"` // "allowed" | "blocked" | "inactive" | "unknown"
	FirewallNote     string `json:"firewallNote,omitempty"`
	EstablishedCount int    `json:"establishedCount"`
	TotalConnCount   int    `json:"totalConnCount"`
}

// SocketConnItem 描述一条实时的入站或出站网络连接
type SocketConnItem struct {
	Direction      string `json:"direction"` // "inbound" | "outbound"
	Protocol       string `json:"protocol"`
	ProtoFamily    string `json:"protoFamily"`
	State          string `json:"state"`
	RawState       string `json:"rawState,omitempty"`
	LocalAddress   string `json:"localAddress"`
	LocalPort      int    `json:"localPort"`
	RemoteAddress  string `json:"remoteAddress"`
	RemotePort     int    `json:"remotePort"`
	Scope          string `json:"scope"` // "loopback" | "lan" | "wan"
	PID            string `json:"pid,omitempty"`
	ProcessName    string `json:"processName,omitempty"`
	ProcessCommand string `json:"processCommand,omitempty"`
	ServiceHint    string `json:"serviceHint,omitempty"`
}

// OutboundTargetAgg 按远端地址+目的端口+本机进程聚合的出站连接概览
type OutboundTargetAgg struct {
	Protocol         string `json:"protocol"`
	ProtoFamily      string `json:"protoFamily"`
	RemoteAddress    string `json:"remoteAddress"`
	RemotePort       int    `json:"remotePort"`
	ServiceHint      string `json:"serviceHint,omitempty"`
	ProcessName      string `json:"processName,omitempty"`
	PID              string `json:"pid,omitempty"`
	Scope            string `json:"scope"`
	TotalCount       int    `json:"totalCount"`
	EstablishedCount int    `json:"establishedCount"`
	StatesSummary    string `json:"statesSummary"`
}

// ConnStateCount 按 Socket 状态汇总数量
type ConnStateCount struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

// FirewallSnapshot 本机防火墙（firewalld / ufw / iptables / nftables）只读快照
type FirewallSnapshot struct {
	Engine           string             `json:"engine"` // "firewalld" | "ufw" | "iptables" | "nftables" | "none" | "unknown"
	Active           bool               `json:"active"`
	Manageable       bool               `json:"manageable"`
	AvailableEngines []string           `json:"availableEngines,omitempty"`
	ActiveZone       string             `json:"activeZone,omitempty"`
	PermissionDenied bool               `json:"permissionDenied"`
	DefaultInbound   string             `json:"defaultInbound,omitempty"`
	DefaultOutbound  string             `json:"defaultOutbound,omitempty"`
	AllowedServices  []string           `json:"allowedServices,omitempty"`
	AllowedPorts     []FirewallRuleItem `json:"allowedPorts,omitempty"`
	OutboundRules    []FirewallRuleItem `json:"outboundRules,omitempty"`
	RawRules         []string           `json:"rawRules,omitempty"`
	Summary          string             `json:"summary"`
}

// FirewallRuleItem 单条防火墙出入站规则摘要
type FirewallRuleItem struct {
	PortSpec    string `json:"portSpec"`
	Protocol    string `json:"protocol"`
	Direction   string `json:"direction"` // "in" | "out"
	Action      string `json:"action"`    // "allow" | "deny"
	Source      string `json:"source,omitempty"`
	ZoneOrChain string `json:"zoneOrChain,omitempty"`
}

const portsInspectScript = `
echo "===TOOL==="
if command -v ss >/dev/null 2>&1; then
  echo "ss"
elif command -v netstat >/dev/null 2>&1; then
  echo "netstat"
else
  echo "none"
fi

echo "===LISTENING==="
ss -tulpn 2>/dev/null || netstat -tulpn 2>/dev/null || true

echo "===CONN_STATES==="
if command -v ss >/dev/null 2>&1; then
  ss -taun 2>/dev/null | awk 'NR==1{has_netid=($1=="Netid")} NR>1{st=(has_netid?$2:$1); if(st!="" && st!="State") cnt[st]++} END{for(k in cnt) printf "%s\t%d\n", k, cnt[k]}'
elif command -v netstat >/dev/null 2>&1; then
  netstat -tan 2>/dev/null | awk '/^(tcp|tcp6)/{st=$6; if(st=="") st="UNKNOWN"; cnt[st]++} END{for(k in cnt) printf "%s\t%d\n", k, cnt[k]}'
fi

echo "===CONNECTIONS==="
(ss -tunap 2>/dev/null || netstat -tunap 2>/dev/null) | awk '
  /^(Netid|Active|Proto)/ { next }
  /(^|[[:space:]])LISTEN([[:space:]]|$)/ { next }
  /TIME[-_]WAIT/ { if (tw < 150) { tw++; tw_lines[tw] = $0 } next }
  { if (act < 600) { act++; print $0 } }
  END { for (i = 1; i <= tw; i++) print tw_lines[i] }
'

echo "===DOCKER==="
if command -v docker >/dev/null 2>&1; then
  docker ps --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Ports}}\t{{.Status}}' 2>/dev/null || true
fi

echo "===PROCS==="
ps -eo pid=,comm=,args= 2>/dev/null | head -n 300 || ps 2>/dev/null | head -n 200 || true

echo "===FW_META==="
FW_ENGINE="none"
FW_ACTIVE="false"
AVAIL=""
if command -v firewall-cmd >/dev/null 2>&1; then
  AVAIL="${AVAIL}firewalld,"
  FW_ENGINE="firewalld"
  FW_STATE=$(systemctl is-active firewalld 2>/dev/null || firewall-cmd --state 2>/dev/null || true)
  if printf '%s' "$FW_STATE" | grep -qiE '^active$|^running$'; then
    FW_ACTIVE="true"
  fi
fi
if command -v ufw >/dev/null 2>&1; then
  AVAIL="${AVAIL}ufw,"
  if [ "$FW_ENGINE" = "none" ]; then
    FW_ENGINE="ufw"
  fi
  UFW_SYS=$(systemctl is-active ufw 2>/dev/null || true)
  UFW_RAW=$(ufw status verbose 2>/dev/null || sudo -n ufw status verbose 2>/dev/null || true)
  if printf '%s' "$UFW_RAW" | grep -qi "Status: active"; then
    FW_ENGINE="ufw"
    FW_ACTIVE="true"
  elif [ "$UFW_SYS" = "active" ] && [ "$FW_ENGINE" = "ufw" ]; then
    FW_ACTIVE="true"
  fi
fi
if command -v iptables >/dev/null 2>&1; then
  AVAIL="${AVAIL}iptables,"
fi
if command -v nft >/dev/null 2>&1; then
  AVAIL="${AVAIL}nftables,"
fi
echo "engine=$FW_ENGINE"
echo "active=$FW_ACTIVE"
echo "available=${AVAIL%,}"

echo "===FW_FIREWALLD==="
if [ "$FW_ENGINE" = "firewalld" ]; then
  if [ "$FW_ACTIVE" = "true" ]; then
    firewall-cmd --get-active-zones 2>/dev/null || sudo -n firewall-cmd --get-active-zones 2>/dev/null || echo "__PERM_DENIED__"
    echo "---ALL_ZONES---"
    firewall-cmd --list-all-zones 2>/dev/null || sudo -n firewall-cmd --list-all-zones 2>/dev/null || true
    echo "---DIRECT---"
    firewall-cmd --direct --get-all-rules 2>/dev/null || sudo -n firewall-cmd --direct --get-all-rules 2>/dev/null || true
  elif command -v firewall-offline-cmd >/dev/null 2>&1; then
    echo "---OFFLINE_ZONE---"
    firewall-offline-cmd --get-default-zone 2>/dev/null || sudo -n firewall-offline-cmd --get-default-zone 2>/dev/null || true
    echo "---ALL_ZONES---"
    firewall-offline-cmd --list-all 2>/dev/null || sudo -n firewall-offline-cmd --list-all 2>/dev/null || true
  fi
fi

echo "===FW_UFW==="
if command -v ufw >/dev/null 2>&1; then
  ufw status verbose 2>&1 || sudo -n ufw status verbose 2>&1 || true
fi

echo "===FW_IPTABLES==="
if [ "$FW_ENGINE" = "none" ]; then
  if command -v iptables >/dev/null 2>&1; then
    (iptables -S INPUT 2>/dev/null && iptables -S OUTPUT 2>/dev/null) || (sudo -n iptables -S INPUT 2>/dev/null && sudo -n iptables -S OUTPUT 2>/dev/null) || echo "__IPT_PERM_DENIED__"
  fi
  if command -v nft >/dev/null 2>&1; then
    nft list ruleset 2>/dev/null | head -n 120 || sudo -n nft list ruleset 2>/dev/null | head -n 120 || true
  fi
fi
echo "===END==="
`

var wellKnownPortHints = map[int]string{
	21:    "FTP",
	22:    "SSH",
	25:    "SMTP",
	53:    "DNS",
	80:    "HTTP",
	110:   "POP3",
	123:   "NTP",
	143:   "IMAP",
	443:   "HTTPS",
	465:   "SMTPS",
	587:   "SMTP",
	631:   "CUPS",
	873:   "Rsync",
	993:   "IMAPS",
	995:   "POP3S",
	1433:  "SQL Server",
	1521:  "Oracle DB",
	2181:  "ZooKeeper",
	2375:  "Docker API",
	2376:  "Docker TLS",
	2379:  "etcd",
	3000:  "Web App",
	3306:  "MySQL",
	3389:  "RDP",
	4369:  "EPMD",
	5000:  "Registry / App",
	5432:  "PostgreSQL",
	5672:  "RabbitMQ",
	6379:  "Redis",
	6443:  "Kubernetes API",
	7000:  "HTTP / Admin",
	8000:  "HTTP App",
	8080:  "HTTP / Proxy",
	8081:  "HTTP / Admin",
	8123:  "ClickHouse",
	8443:  "HTTPS Alt",
	8848:  "Nacos",
	9000:  "MinIO / PHP-FPM",
	9001:  "Supervisor / MinIO",
	9090:  "Prometheus / Cockpit",
	9092:  "Kafka",
	9100:  "Node Exporter",
	9200:  "Elasticsearch",
	9300:  "ES Cluster",
	9876:  "RocketMQ",
	10911: "RocketMQ Broker",
	11211: "Memcached",
	15672: "RabbitMQ UI",
	27017: "MongoDB",
}

var firewallServicePorts = map[string][]struct {
	port  int
	proto string
}{
	"ssh":         {{22, "tcp"}},
	"http":        {{80, "tcp"}},
	"https":       {{443, "tcp"}},
	"mysql":       {{3306, "tcp"}},
	"postgresql":  {{5432, "tcp"}},
	"redis":       {{6379, "tcp"}},
	"mongodb":     {{27017, "tcp"}},
	"ftp":         {{21, "tcp"}},
	"smtp":        {{25, "tcp"}},
	"smtps":       {{465, "tcp"}},
	"submission":  {{587, "tcp"}},
	"dns":         {{53, "tcp"}, {53, "udp"}},
	"ntp":         {{123, "udp"}},
	"cockpit":     {{9090, "tcp"}},
	"dhcpv6-client": {{546, "udp"}},
	"rsyncd":      {{873, "tcp"}},
	"docker-swarm": {{2377, "tcp"}, {7946, "tcp"}, {7946, "udp"}, {4789, "udp"}},
}

// InspectPorts 获取服务器监听端口、出入站活跃连接及防火墙出入策略（10 秒并发合并缓存）
func (d *Detector) InspectPorts(cfg config.ServerConfig, force bool) (*PortOverviewReport, error) {
	key := "ports|" + sshpool.ServerCachePrefix(cfg)
	val, err := d.pool.DoCoalesced(key, 10*time.Second, force, func() (any, error) {
		out, err := d.pool.RunCommand(cfg, portsInspectScript, 12*time.Second)
		if err != nil {
			return nil, fmt.Errorf("采集端口与出入站状态失败: %w", err)
		}
		return ParsePortsInspectOutput(out), nil
	})
	if err != nil {
		return nil, err
	}
	report, _ := val.(*PortOverviewReport)
	return report, nil
}

// ParsePortsInspectOutput 解析单次端口与防火墙嗅探脚本输出，便于单元测试覆盖各 Linux 发行版格式
func ParsePortsInspectOutput(out string) *PortOverviewReport {
	sections := parseSections(out)
	toolUsed := "ss"
	if lines := sections["TOOL"]; len(lines) > 0 {
		if t := strings.TrimSpace(lines[0]); t != "" {
			toolUsed = t
		}
	}

	rawListening := parseListeningPorts(sections["LISTENING"])
	dockerList := parseDockerContainers(sections["DOCKER"])
	procCmdMap := parseProcessCommands(sections["PROCS"])
	dockerPortMap := buildDockerHostPortMap(dockerList)

	firewall := parseFirewallSections(sections)

	// 构建监听端口主键集合用于精准区分入站与出站
	listeningItems := make([]ListeningPortItem, 0, len(rawListening))
	listenKeySet := make(map[string]bool)
	listenIndexByProtoPort := make(map[string][]int)

	for _, lp := range rawListening {
		family := normalizeProtoFamily(lp.Proto)
		listenKeySet[fmt.Sprintf("%s:%d", family, lp.Port)] = true

		exposure := "loopback"
		if lp.IsPublic {
			exposure = "public"
		}
		cmd := firstNonEmptyCmd(lp.AllPIDs, procCmdMap)
		if cmd == "" && lp.PID != "" {
			cmd = procCmdMap[lp.PID]
		}
		containerImg := ""
		containerName := ""
		containerID := ""
		if c, ok := matchDockerContainerForPort(dockerPortMap, family, lp.Port); ok {
			containerID = c.ID
			containerName = c.Name
			containerImg = c.Image
		}

		hint := inferProcessServiceHint(lp.Port, lp.ProcessName, cmd, containerImg)
		if hint == "" {
			hint = wellKnownPortHints[lp.Port]
		}
		if hint == "" && lp.ProcessName != "" {
			hint = strings.TrimSpace(lp.ProcessName)
		}

		fwStatus, fwNote := evaluateListeningFirewall(lp.Port, family, exposure, firewall)

		item := ListeningPortItem{
			Protocol:       lp.Proto,
			ProtoFamily:    family,
			BindAddress:    lp.BindIP,
			Port:           lp.Port,
			PID:            lp.PID,
			ProcessName:    lp.ProcessName,
			ProcessCommand: cmd,
			ServiceHint:    hint,
			Exposure:       exposure,
			FirewallStatus: fwStatus,
			FirewallNote:   fwNote,
		}

		if containerID != "" {
			item.ContainerID = containerID
			item.ContainerName = containerName
			item.Image = containerImg
			if (item.ProcessName == "" || item.ProcessName == "docker-proxy") && inferProcessServiceHint(lp.Port, lp.ProcessName, cmd, containerImg) == "" {
				item.ServiceHint = containerName
			}
		}

		idx := len(listeningItems)
		listeningItems = append(listeningItems, item)
		k := fmt.Sprintf("%s:%d", family, lp.Port)
		listenIndexByProtoPort[k] = append(listenIndexByProtoPort[k], idx)
	}

	sort.Slice(listeningItems, func(i, j int) bool {
		if listeningItems[i].Port != listeningItems[j].Port {
			return listeningItems[i].Port < listeningItems[j].Port
		}
		return listeningItems[i].Protocol < listeningItems[j].Protocol
	})
	// 排序后重建索引映射
	listenIndexByProtoPort = make(map[string][]int)
	for idx, it := range listeningItems {
		k := fmt.Sprintf("%s:%d", it.ProtoFamily, it.Port)
		listenIndexByProtoPort[k] = append(listenIndexByProtoPort[k], idx)
	}

	connections := parseSocketConnections(sections["CONNECTIONS"], listenKeySet, procCmdMap)

	// 回填监听端口连接数 & 聚合出站目标
	type outAggKey struct {
		protoFamily string
		remoteAddr  string
		remotePort  int
		pid         string
		proc        string
	}
	outAggMap := make(map[outAggKey]*OutboundTargetAgg)
	outStateTracker := make(map[outAggKey]map[string]int)

	inboundCount := 0
	outboundCount := 0
	for _, conn := range connections {
		if conn.Direction == "inbound" {
			inboundCount++
			k := fmt.Sprintf("%s:%d", conn.ProtoFamily, conn.LocalPort)
			for _, idx := range listenIndexByProtoPort[k] {
				listeningItems[idx].TotalConnCount++
				if conn.State == "ESTABLISHED" {
					listeningItems[idx].EstablishedCount++
				}
			}
		} else {
			outboundCount++
			ak := outAggKey{
				protoFamily: conn.ProtoFamily,
				remoteAddr:  conn.RemoteAddress,
				remotePort:  conn.RemotePort,
				pid:         conn.PID,
				proc:        conn.ProcessName,
			}
			agg, exists := outAggMap[ak]
			if !exists {
				agg = &OutboundTargetAgg{
					Protocol:      conn.Protocol,
					ProtoFamily:   conn.ProtoFamily,
					RemoteAddress: conn.RemoteAddress,
					RemotePort:    conn.RemotePort,
					ServiceHint:   conn.ServiceHint,
					ProcessName:   conn.ProcessName,
					PID:           conn.PID,
					Scope:         conn.Scope,
				}
				outAggMap[ak] = agg
				outStateTracker[ak] = make(map[string]int)
			}
			agg.TotalCount++
			if conn.State == "ESTABLISHED" {
				agg.EstablishedCount++
			}
			outStateTracker[ak][conn.State]++
		}
	}

	outboundTargets := make([]OutboundTargetAgg, 0, len(outAggMap))
	for ak, agg := range outAggMap {
		agg.StatesSummary = formatStateMapSummary(outStateTracker[ak])
		outboundTargets = append(outboundTargets, *agg)
	}
	sort.Slice(outboundTargets, func(i, j int) bool {
		if outboundTargets[i].EstablishedCount != outboundTargets[j].EstablishedCount {
			return outboundTargets[i].EstablishedCount > outboundTargets[j].EstablishedCount
		}
		if outboundTargets[i].TotalCount != outboundTargets[j].TotalCount {
			return outboundTargets[i].TotalCount > outboundTargets[j].TotalCount
		}
		return outboundTargets[i].RemotePort < outboundTargets[j].RemotePort
	})

	stateCounts := parseConnStateCounts(sections["CONN_STATES"], connections)

	summary := buildPortSummary(listeningItems, connections, outboundTargets, stateCounts)
	if inboundCount+outboundCount >= 740 {
		summary.ConnectionsTruncated = true
	}

	return &PortOverviewReport{
		CollectedAt:     time.Now().Format(time.RFC3339),
		ToolUsed:        toolUsed,
		Summary:         summary,
		ListeningPorts:  listeningItems,
		Connections:     connections,
		OutboundTargets: outboundTargets,
		StateCounts:     stateCounts,
		Firewall:        firewall,
	}
}

func normalizeProtoFamily(proto string) string {
	p := strings.ToLower(strings.TrimSpace(proto))
	if strings.HasPrefix(p, "udp") {
		return "udp"
	}
	return "tcp"
}

type dockerPortEntry struct {
	proto string
	port  int
}

func buildDockerHostPortMap(containers []DockerContainerInfo) map[dockerPortEntry]DockerContainerInfo {
	m := make(map[dockerPortEntry]DockerContainerInfo)
	for _, c := range containers {
		if strings.TrimSpace(c.Ports) == "" {
			continue
		}
		for _, seg := range strings.Split(c.Ports, ",") {
			seg = strings.TrimSpace(seg)
			proto := "tcp"
			if strings.Contains(strings.ToLower(seg), "/udp") {
				proto = "udp"
			}
			for _, hp := range extractAllHostPorts(seg) {
				entry := dockerPortEntry{proto: proto, port: hp}
				if _, exists := m[entry]; !exists {
					m[entry] = c
				}
			}
		}
	}
	return m
}

func matchDockerContainerForPort(m map[dockerPortEntry]DockerContainerInfo, family string, port int) (DockerContainerInfo, bool) {
	if c, ok := m[dockerPortEntry{proto: family, port: port}]; ok {
		return c, true
	}
	if family != "tcp" {
		if c, ok := m[dockerPortEntry{proto: "tcp", port: port}]; ok {
			return c, true
		}
	}
	return DockerContainerInfo{}, false
}

func normalizeSocketState(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch s {
	case "ESTAB", "ESTABLISHED":
		return "ESTABLISHED"
	case "TIME-WAIT", "TIME_WAIT":
		return "TIME_WAIT"
	case "CLOSE-WAIT", "CLOSE_WAIT":
		return "CLOSE_WAIT"
	case "SYN-SENT", "SYN_SENT":
		return "SYN_SENT"
	case "SYN-RECV", "SYN_RECV":
		return "SYN_RECV"
	case "FIN-WAIT-1", "FIN_WAIT1":
		return "FIN_WAIT1"
	case "FIN-WAIT-2", "FIN_WAIT2":
		return "FIN_WAIT2"
	case "LAST-ACK", "LAST_ACK":
		return "LAST_ACK"
	case "CLOSING":
		return "CLOSING"
	case "CLOSE", "CLOSED":
		return "CLOSED"
	case "UNCONN":
		return "UNCONN"
	case "LISTEN", "LISTENING":
		return "LISTEN"
	default:
		if s == "" {
			return "UNKNOWN"
		}
		return strings.ReplaceAll(s, "-", "_")
	}
}

func splitAddrPort(token string) (ipStr string, port int, ok bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", 0, false
	}
	idx := strings.LastIndex(token, ":")
	if idx == -1 {
		return "", 0, false
	}
	host := token[:idx]
	portStr := token[idx+1:]
	if portStr == "*" {
		port = 0
	} else {
		p, err := strconv.Atoi(portStr)
		if err != nil {
			return "", 0, false
		}
		port = p
	}
	host = strings.Trim(host, "[]")
	if zoneIdx := strings.Index(host, "%"); zoneIdx != -1 {
		host = host[:zoneIdx]
	}
	if host == "" || host == "*" {
		host = "0.0.0.0"
	}
	return host, port, true
}

func classifyAddressScope(remoteIP string, localIP string) string {
	for _, raw := range []string{remoteIP, localIP} {
		if raw == "127.0.0.1" || raw == "::1" || raw == "::ffff:127.0.0.1" {
			return "loopback"
		}
	}
	ip := net.ParseIP(strings.TrimSpace(remoteIP))
	if ip == nil {
		return "wan"
	}
	if ip.IsLoopback() {
		return "loopback"
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return "lan"
	}
	return "wan"
}

func isWildcardZeroAddr(ip string, port int) bool {
	if port > 0 {
		return false
	}
	return ip == "0.0.0.0" || ip == "::" || ip == "*" || ip == ""
}

func parseSocketConnections(lines []string, listenKeySet map[string]bool, procCmdMap map[string]string) []SocketConnItem {
	conns := make([]SocketConnItem, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "Netid") || strings.HasPrefix(line, "Active") || strings.HasPrefix(line, "Proto") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if !strings.HasPrefix(proto, "tcp") && !strings.HasPrefix(proto, "udp") {
			continue
		}
		family := normalizeProtoFamily(proto)

		// 找出 Local:Port 与 Remote:Port 两个相邻字段（兼容 ss 与 netstat 列偏移差异）
		var localAddr, remoteAddr string
		var localPort, remotePort int
		localFieldIdx := -1
		for i := 1; i < len(fields)-1; i++ {
			if strings.HasPrefix(fields[i], "users:") {
				break
			}
			lip, lp, ok1 := splitAddrPort(fields[i])
			rip, rp, ok2 := splitAddrPort(fields[i+1])
			if ok1 && ok2 {
				localAddr, localPort = lip, lp
				remoteAddr, remotePort = rip, rp
				localFieldIdx = i
				break
			}
		}
		if localFieldIdx == -1 || localPort <= 0 || isWildcardZeroAddr(remoteAddr, remotePort) {
			continue
		}

		// 提取状态：ss 在第 2 列（fields[1]），netstat 在 remoteAddr 后一列
		rawState := ""
		if localFieldIdx > 1 && fields[1] != "" && !isDigitsOnly(fields[1]) {
			rawState = fields[1]
		} else if localFieldIdx+2 < len(fields) && !strings.Contains(fields[localFieldIdx+2], "/") && !strings.HasPrefix(fields[localFieldIdx+2], "users:") {
			rawState = fields[localFieldIdx+2]
		} else if family == "udp" {
			rawState = "UNCONN"
		}
		normState := normalizeSocketState(rawState)
		if normState == "LISTEN" {
			continue
		}

		var pid, proc string
		if um := reSSUser.FindStringSubmatch(line); len(um) >= 3 {
			proc = um[1]
			pid = um[2]
		} else if nm := reNetstat.FindStringSubmatch(line); len(nm) >= 3 {
			pid = nm[1]
			proc = nm[2]
		}

		direction := "outbound"
		hintPort := remotePort
		if listenKeySet[fmt.Sprintf("%s:%d", family, localPort)] {
			direction = "inbound"
			hintPort = localPort
		}

		hint := wellKnownPortHints[hintPort]
		if hint == "" && proc != "" {
			hint = proc
		}

		conns = append(conns, SocketConnItem{
			Direction:      direction,
			Protocol:       proto,
			ProtoFamily:    family,
			State:          normState,
			RawState:       rawState,
			LocalAddress:   localAddr,
			LocalPort:      localPort,
			RemoteAddress:  remoteAddr,
			RemotePort:     remotePort,
			Scope:          classifyAddressScope(remoteAddr, localAddr),
			PID:            pid,
			ProcessName:    proc,
			ProcessCommand: procCmdMap[pid],
			ServiceHint:    hint,
		})
	}

	sort.Slice(conns, func(i, j int) bool {
		if conns[i].State != conns[j].State {
			if conns[i].State == "ESTABLISHED" {
				return true
			}
			if conns[j].State == "ESTABLISHED" {
				return false
			}
		}
		if conns[i].Direction != conns[j].Direction {
			return conns[i].Direction < conns[j].Direction
		}
		return conns[i].LocalPort < conns[j].LocalPort
	})
	return conns
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseConnStateCounts(lines []string, fallbackConns []SocketConnItem) []ConnStateCount {
	merged := make(map[string]int)
	for _, raw := range lines {
		parts := strings.Split(strings.TrimSpace(raw), "\t")
		if len(parts) != 2 {
			continue
		}
		st := normalizeSocketState(parts[0])
		cnt, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || cnt <= 0 || st == "LISTEN" {
			continue
		}
		merged[st] += cnt
	}
	if len(merged) == 0 {
		for _, c := range fallbackConns {
			merged[c.State]++
		}
	}

	res := make([]ConnStateCount, 0, len(merged))
	for st, cnt := range merged {
		res = append(res, ConnStateCount{State: st, Count: cnt})
	}
	sort.Slice(res, func(i, j int) bool {
		if res[i].Count != res[j].Count {
			return res[i].Count > res[j].Count
		}
		return res[i].State < res[j].State
	})
	return res
}

func buildPortSummary(
	listening []ListeningPortItem,
	conns []SocketConnItem,
	outTargets []OutboundTargetAgg,
	stateCounts []ConnStateCount,
) PortSummaryStats {
	stats := PortSummaryStats{
		ListeningTotal:      len(listening),
		OutboundTargetCount: len(outTargets),
	}
	for _, l := range listening {
		if l.Exposure == "public" {
			stats.PublicListening++
		} else {
			stats.LoopbackListening++
		}
		if l.ContainerName != "" {
			stats.DockerMappedListening++
		}
	}
	for _, c := range conns {
		if c.Direction == "inbound" {
			stats.InboundCount++
		} else {
			stats.OutboundCount++
		}
	}
	for _, sc := range stateCounts {
		switch sc.State {
		case "ESTABLISHED":
			stats.ActiveEstablished = sc.Count
		case "TIME_WAIT":
			stats.TimeWaitCount = sc.Count
		case "CLOSE_WAIT":
			stats.CloseWaitCount = sc.Count
		}
	}
	return stats
}

func formatStateMapSummary(m map[string]int) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[k]))
	}
	return strings.Join(parts, " / ")
}

// ---- 防火墙解析与监听端口放行评估 ----

func parseFirewallSections(sections map[string][]string) FirewallSnapshot {
	engine := "none"
	active := false
	var available []string
	for _, line := range sections["FW_META"] {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "engine=") {
			engine = strings.TrimPrefix(line, "engine=")
		} else if strings.HasPrefix(line, "active=") {
			active = strings.TrimPrefix(line, "active=") == "true"
		} else if strings.HasPrefix(line, "available=") {
			rawAvail := strings.TrimPrefix(line, "available=")
			for _, item := range strings.Split(rawAvail, ",") {
				item = strings.TrimSpace(item)
				if item != "" {
					available = append(available, item)
				}
			}
		}
	}

	var snap FirewallSnapshot
	switch engine {
	case "firewalld":
		snap = parseFirewalldOutput(sections["FW_FIREWALLD"], active)
	case "ufw":
		snap = parseUFWOutput(sections["FW_UFW"], active)
	default:
		if lines := sections["FW_UFW"]; len(lines) > 0 {
			joined := strings.ToLower(strings.Join(lines, "\n"))
			if strings.Contains(joined, "status: active") || strings.Contains(joined, "status: inactive") || strings.Contains(joined, "need to be root") {
				snap = parseUFWOutput(lines, strings.Contains(joined, "status: active"))
				break
			}
		}
		snap = parseIPTablesOrNFT(sections["FW_IPTABLES"])
	}
	snap.AvailableEngines = available
	if !snap.Manageable && len(available) > 0 {
		for _, av := range available {
			if av == "firewalld" || av == "ufw" || av == "iptables" {
				snap.Manageable = true
				break
			}
		}
	}
	return snap
}

func parseFirewalldOutput(lines []string, active bool) FirewallSnapshot {
	snap := FirewallSnapshot{
		Engine:          "firewalld",
		Active:          active,
		Manageable:      true,
		ActiveZone:      "public",
		DefaultInbound:  "DENY (非放行端口拦截)",
		DefaultOutbound: "ALLOW (默认出站放行)",
	}

	joined := strings.Join(lines, "\n")
	if active && (strings.Contains(joined, "__PERM_DENIED__") || strings.TrimSpace(joined) == "---ALL_ZONES---\n---DIRECT---") {
		snap.PermissionDenied = true
		snap.Summary = "firewalld 运行中，当前 SSH 账号无权读取具体规则（需 root 权限）"
		return snap
	}

	activeZones := make(map[string]bool)
	mode := "active_zones"
	currentZone := ""
	currentZoneActive := false

	svcSet := make(map[string]bool)
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "---OFFLINE_ZONE---" {
			mode = "offline_zone"
			continue
		}
		if trimmed == "---ALL_ZONES---" {
			mode = "all_zones"
			continue
		}
		if trimmed == "---DIRECT---" {
			mode = "direct"
			continue
		}
		if trimmed == "" || trimmed == "__PERM_DENIED__" {
			continue
		}

		switch mode {
		case "active_zones":
			// 非缩进行通常是 zone 名（如 public），下一行为 interfaces/sources
			if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") && !strings.Contains(trimmed, ":") {
				activeZones[trimmed] = true
				if snap.ActiveZone == "public" || snap.ActiveZone == "" {
					snap.ActiveZone = trimmed
				}
			}
		case "offline_zone":
			if trimmed != "" {
				snap.ActiveZone = strings.Fields(trimmed)[0]
				activeZones[snap.ActiveZone] = true
			}
		case "all_zones":
			if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
				zoneName := strings.Fields(trimmed)[0]
				currentZone = zoneName
				currentZoneActive = !active || len(activeZones) == 0 || activeZones[zoneName] || strings.Contains(trimmed, "(active)")
				if currentZoneActive && snap.ActiveZone == "" {
					snap.ActiveZone = zoneName
				}
				continue
			}
			if !currentZoneActive {
				continue
			}
			if strings.HasPrefix(trimmed, "target:") {
				tgt := strings.TrimSpace(strings.TrimPrefix(trimmed, "target:"))
				if strings.EqualFold(tgt, "ACCEPT") {
					snap.DefaultInbound = "ALLOW (Zone Target=ACCEPT)"
				}
			} else if strings.HasPrefix(trimmed, "services:") {
				for _, svc := range strings.Fields(strings.TrimPrefix(trimmed, "services:")) {
					if !svcSet[svc] {
						svcSet[svc] = true
						snap.AllowedServices = append(snap.AllowedServices, svc)
					}
					for _, sp := range firewallServicePorts[svc] {
						snap.AllowedPorts = append(snap.AllowedPorts, FirewallRuleItem{
							PortSpec:    strconv.Itoa(sp.port),
							Protocol:    sp.proto,
							Direction:   "in",
							Action:      "allow",
							Source:      "service:" + svc,
							ZoneOrChain: currentZone,
						})
					}
				}
			} else if strings.HasPrefix(trimmed, "ports:") {
				for _, pSpec := range strings.Fields(strings.TrimPrefix(trimmed, "ports:")) {
					portPart, protoPart := splitPortProtoSpec(pSpec)
					if portPart != "" {
						snap.AllowedPorts = append(snap.AllowedPorts, FirewallRuleItem{
							PortSpec:    portPart,
							Protocol:    protoPart,
							Direction:   "in",
							Action:      "allow",
							ZoneOrChain: currentZone,
						})
					}
				}
			} else if strings.HasPrefix(trimmed, "rich rules:") {
				snap.RawRules = append(snap.RawRules, trimmed)
			} else if strings.HasPrefix(trimmed, "rule ") {
				snap.RawRules = append(snap.RawRules, trimmed)
				if strings.Contains(trimmed, "port=") {
					if r, ok := parseFirewalldRichRule(trimmed, currentZone); ok {
						snap.AllowedPorts = append(snap.AllowedPorts, r)
					}
				}
			}
		case "direct":
			snap.RawRules = append(snap.RawRules, trimmed)
			lower := strings.ToLower(trimmed)
			if strings.Contains(lower, " output ") {
				act := "allow"
				if strings.Contains(lower, "drop") || strings.Contains(lower, "reject") {
					act = "deny"
				}
				snap.OutboundRules = append(snap.OutboundRules, FirewallRuleItem{
					PortSpec:    extractDportFromArgs(trimmed),
					Protocol:    extractProtoFromArgs(trimmed),
					Direction:   "out",
					Action:      act,
					ZoneOrChain: "direct:OUTPUT",
				})
			}
		}
	}

	if !active {
		snap.Summary = "firewalld 已安装但未开启（支持一键开启，下列规则将在开启后生效）"
		return snap
	}
	snap.Summary = fmt.Sprintf("firewalld 运行中（放行服务 %d 项，开放端口规则 %d 条）", len(snap.AllowedServices), len(snap.AllowedPorts))
	return snap
}

func parseFirewalldRichRule(rule, zone string) (FirewallRuleItem, bool) {
	var portVal, protoVal, srcVal string
	for _, f := range strings.Fields(rule) {
		if strings.HasPrefix(f, "port=\"") {
			portVal = strings.Trim(strings.TrimPrefix(f, "port="), "\"")
		} else if strings.HasPrefix(f, "protocol=\"") {
			protoVal = strings.Trim(strings.TrimPrefix(f, "protocol="), "\"")
		} else if strings.HasPrefix(f, "address=\"") {
			srcVal = strings.Trim(strings.TrimPrefix(f, "address="), "\"")
		}
	}
	if portVal == "" {
		return FirewallRuleItem{}, false
	}
	if protoVal == "" {
		protoVal = "tcp"
	}
	action := "allow"
	if strings.Contains(rule, "reject") || strings.Contains(rule, "drop") {
		action = "deny"
	}
	return FirewallRuleItem{
		PortSpec:    portVal,
		Protocol:    protoVal,
		Direction:   "in",
		Action:      action,
		Source:      srcVal,
		ZoneOrChain: zone,
	}, true
}

func parseUFWOutput(lines []string, active bool) FirewallSnapshot {
	snap := FirewallSnapshot{
		Engine:     "ufw",
		Active:     active,
		Manageable: true,
	}
	joined := strings.Join(lines, "\n")
	if strings.Contains(strings.ToLower(joined), "need to be root") || strings.Contains(strings.ToLower(joined), "permission denied") {
		snap.PermissionDenied = true
		snap.Summary = "ufw 已安装，当前 SSH 账号无权读取状态（需 root 或免密 sudo）"
		return snap
	}
	if !active && strings.Contains(strings.ToLower(joined), "status: inactive") {
		snap.Summary = "ufw 已安装但未开启（支持一键开启）"
		return snap
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "default:") {
			if strings.Contains(lower, "deny (incoming)") || strings.Contains(lower, "reject (incoming)") {
				snap.DefaultInbound = "DENY (默认入站拦截)"
			} else if strings.Contains(lower, "allow (incoming)") {
				snap.DefaultInbound = "ALLOW (默认入站放行)"
			}
			if strings.Contains(lower, "allow (outgoing)") {
				snap.DefaultOutbound = "ALLOW (默认出站放行)"
			} else if strings.Contains(lower, "deny (outgoing)") || strings.Contains(lower, "reject (outgoing)") {
				snap.DefaultOutbound = "DENY (默认出站拦截)"
			}
			continue
		}
		if strings.HasPrefix(line, "--") || strings.HasPrefix(line, "To ") || strings.HasPrefix(lower, "status:") || strings.HasPrefix(lower, "logging:") || strings.HasPrefix(lower, "new profiles:") {
			continue
		}

		// 例如：22/tcp ALLOW IN Anywhere  或  443/tcp DENY OUT Anywhere
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		toCol := fields[0]
		action := "allow"
		dir := "in"
		srcStartIdx := 2
		for idx := 1; idx < len(fields); idx++ {
			fu := strings.ToUpper(fields[idx])
			if fu == "ALLOW" || fu == "DENY" || fu == "REJECT" || fu == "LIMIT" {
				if fu == "DENY" || fu == "REJECT" {
					action = "deny"
				}
				srcStartIdx = idx + 1
				if idx+1 < len(fields) {
					nextU := strings.ToUpper(fields[idx+1])
					if nextU == "IN" || nextU == "OUT" || nextU == "FWD" {
						if nextU == "OUT" {
							dir = "out"
						}
						srcStartIdx = idx + 2
					}
				}
				break
			}
		}
		// 跳过 (v6) 标记列
		if srcStartIdx < len(fields) && strings.EqualFold(fields[srcStartIdx], "(v6)") {
			srcStartIdx++
		}
		src := ""
		if srcStartIdx < len(fields) {
			src = strings.Join(fields[srcStartIdx:], " ")
		}

		portSpec, proto := splitPortProtoSpec(toCol)
		if portSpec == "" {
			continue
		}
		portSpec = strings.ReplaceAll(portSpec, ":", "-")
		item := FirewallRuleItem{
			PortSpec:    portSpec,
			Protocol:    proto,
			Direction:   dir,
			Action:      action,
			Source:      src,
			ZoneOrChain: "ufw",
		}
		if dir == "out" {
			snap.OutboundRules = append(snap.OutboundRules, item)
		} else {
			snap.AllowedPorts = append(snap.AllowedPorts, item)
		}
		snap.RawRules = append(snap.RawRules, line)
	}

	if snap.DefaultInbound == "" {
		snap.DefaultInbound = "DENY (默认)"
	}
	if snap.DefaultOutbound == "" {
		snap.DefaultOutbound = "ALLOW (默认)"
	}
	snap.Summary = fmt.Sprintf("ufw 已启用（入站规则 %d 条，出站规则 %d 条）", len(snap.AllowedPorts), len(snap.OutboundRules))
	return snap
}

func parseIPTablesOrNFT(lines []string) FirewallSnapshot {
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "__IPT_PERM_DENIED__") {
		return FirewallSnapshot{
			Engine:           "iptables",
			PermissionDenied: true,
			Summary:          "当前 SSH 账号无权读取 iptables / nftables 内核规则（监听与实时出入连接仍正常采集）",
		}
	}
	if strings.TrimSpace(joined) == "" {
		return FirewallSnapshot{
			Engine:          "none",
			Active:          false,
			DefaultInbound:  "ALLOW (未检测到本机防火墙)",
			DefaultOutbound: "ALLOW (未检测到本机防火墙)",
			Summary:         "本机未开启 firewalld / ufw（或无额外规则，实际暴露受云厂商安全组控制）",
		}
	}

	snap := FirewallSnapshot{
		Engine:          "iptables",
		Active:          false,
		Manageable:      true,
		DefaultInbound:  "ACCEPT",
		DefaultOutbound: "ACCEPT",
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "-P INPUT ") {
			policy := strings.TrimPrefix(line, "-P INPUT ")
			snap.DefaultInbound = policy
			if policy != "ACCEPT" {
				snap.Active = true
			}
		} else if strings.HasPrefix(line, "-P OUTPUT ") {
			policy := strings.TrimPrefix(line, "-P OUTPUT ")
			snap.DefaultOutbound = policy
			if policy != "ACCEPT" {
				snap.Active = true
			}
		} else if strings.HasPrefix(line, "-A INPUT ") || strings.HasPrefix(line, "-A OUTPUT ") {
			snap.Active = true
			snap.RawRules = append(snap.RawRules, line)
			dir := "in"
			chain := "INPUT"
			if strings.HasPrefix(line, "-A OUTPUT ") {
				dir = "out"
				chain = "OUTPUT"
			}
			dport := extractDportFromArgs(line)
			proto := extractProtoFromArgs(line)
			action := "allow"
			if strings.Contains(line, " -j DROP") || strings.Contains(line, " -j REJECT") {
				action = "deny"
			} else if !strings.Contains(line, " -j ACCEPT") {
				continue
			}
			if dport == "" {
				continue
			}
			for _, part := range strings.Split(dport, ",") {
				part = strings.ReplaceAll(strings.TrimSpace(part), ":", "-")
				if part == "" {
					continue
				}
				item := FirewallRuleItem{
					PortSpec:    part,
					Protocol:    proto,
					Direction:   dir,
					Action:      action,
					ZoneOrChain: chain,
				}
				if dir == "out" {
					snap.OutboundRules = append(snap.OutboundRules, item)
				} else {
					snap.AllowedPorts = append(snap.AllowedPorts, item)
				}
			}
		} else if strings.Contains(line, "table ") || strings.Contains(line, "dport ") {
			snap.Engine = "nftables"
			snap.Active = true
			snap.RawRules = append(snap.RawRules, line)
		}
	}

	if snap.Active {
		snap.Summary = fmt.Sprintf("%s 策略生效中（入站 %s，出站 %s，端口规则 %d 条）",
			snap.Engine, snap.DefaultInbound, snap.DefaultOutbound, len(snap.AllowedPorts)+len(snap.OutboundRules))
	} else {
		snap.Summary = "iptables 默认策略全部放行（ACCEPT），实际暴露取决于上游云安全组"
	}
	return snap
}

func splitPortProtoSpec(spec string) (string, string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", "tcp"
	}
	if idx := strings.LastIndex(s, "/"); idx != -1 {
		return strings.TrimSpace(s[:idx]), strings.ToLower(strings.TrimSpace(s[idx+1:]))
	}
	return s, "any"
}

func extractDportFromArgs(line string) string {
	fields := strings.Fields(line)
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "--dport" || fields[i] == "--dports" {
			return fields[i+1]
		}
	}
	return ""
}

func extractProtoFromArgs(line string) string {
	fields := strings.Fields(line)
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "-p" || fields[i] == "--protocol" {
			return strings.ToLower(fields[i+1])
		}
	}
	return "any"
}

func evaluateListeningFirewall(port int, protoFamily, exposure string, fw FirewallSnapshot) (status string, note string) {
	if exposure == "loopback" {
		return "allowed", "仅本机回环监听（不暴露外部网络）"
	}
	if fw.PermissionDenied {
		return "unknown", "SSH 非 root，无法确认本机防火墙放行情况"
	}
	if !fw.Active {
		return "inactive", "本机防火墙未拦截（需核查云安全组）"
	}
	// 检查是否命中入站显式 deny / allow
	for _, r := range fw.AllowedPorts {
		if r.Direction != "in" {
			continue
		}
		if r.Protocol != "any" && r.Protocol != "" && r.Protocol != protoFamily {
			continue
		}
		if portMatchesSpec(port, r.PortSpec) {
			if r.Action == "deny" {
				return "blocked", fmt.Sprintf("被本机 %s 规则拦截", fw.Engine)
			}
			srcInfo := "本机防火墙已放行"
			if r.Source != "" {
				srcInfo = fmt.Sprintf("防火墙放行 (%s)", r.Source)
			}
			return "allowed", srcInfo
		}
	}
	if strings.HasPrefix(strings.ToUpper(fw.DefaultInbound), "ACCEPT") || strings.HasPrefix(strings.ToUpper(fw.DefaultInbound), "ALLOW") {
		return "allowed", fmt.Sprintf("%s 默认入站放行", fw.Engine)
	}
	return "blocked", fmt.Sprintf("未在 %s 入站放行列表中", fw.Engine)
}

func inferProcessServiceHint(port int, procName, cmd, containerImage string) string {
	lowerProc := strings.ToLower(procName)
	lowerCmd := strings.ToLower(cmd)
	lowerImg := strings.ToLower(containerImage)
	if strings.Contains(lowerCmd, "jenkins") || strings.Contains(lowerProc, "jenkins") || strings.Contains(lowerImg, "jenkins") {
		if port == 50000 {
			return "Jenkins Agent"
		}
		return "Jenkins"
	}
	return ""
}

func portMatchesSpec(port int, spec string) bool {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return false
	}
	if strings.Contains(spec, "-") {
		bounds := strings.SplitN(spec, "-", 2)
		if len(bounds) == 2 {
			low, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			high, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 == nil && err2 == nil {
				return port >= low && port <= high
			}
		}
		return false
	}
	single, err := strconv.Atoi(spec)
	return err == nil && single == port
}
