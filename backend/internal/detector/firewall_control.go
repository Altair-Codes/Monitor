package detector

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"monitor-server/internal/config"
)

// FirewallToggleRequest 控制启用或关闭远端系统防火墙服务
type FirewallToggleRequest struct {
	Engine  string `json:"engine"`  // "firewalld" | "ufw" | "" (自动探测)
	Enabled bool   `json:"enabled"` // true=开启, false=关闭
}

// FirewallPortRuleRequest 控制新增或删除入站/出站端口规则
type FirewallPortRuleRequest struct {
	Operation      string `json:"operation"`                // "add" | "remove"
	Engine         string `json:"engine,omitempty"`         // "firewalld" | "ufw" | "iptables" | "" (自动探测)
	PortSpec       string `json:"portSpec"`                 // "8080" | "8000-8010"
	Protocol       string `json:"protocol"`                 // "tcp" | "udp" | "both" | "any"(仅删除时)
	Direction      string `json:"direction"`                // "in" | "out"
	Action         string `json:"action"`                   // "allow" | "deny"
	Source         string `json:"source,omitempty"`         // 可选 IP 或 CIDR，或 "service:<name>"
	ZoneOrChain    string `json:"zoneOrChain,omitempty"`    // 可选 firewalld zone / iptables chain
	ServiceName    string `json:"serviceName,omitempty"`    // 可选 firewalld 服务名（移除内置服务放行用）
	ConfirmSSHLock bool   `json:"confirmSshLock,omitempty"` // 显式确认允许操作当前 SSH 管理端口
	EnableFirewall bool   `json:"enableFirewall,omitempty"` // 添加规则时若防火墙未开启则一并开启
}

var (
	reSafeZoneOrChain = regexp.MustCompile(`^[a-zA-Z0-9_:-]{1,32}$`)
	reSafeServiceName = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
)

// ToggleFirewall 安全开启或关闭远端主机的系统防火墙（启用前自动确保当前 SSH 端口放行以防失联）
func (d *Detector) ToggleFirewall(cfg config.ServerConfig, req FirewallToggleRequest) (string, error) {
	engine, err := d.resolveControlEngine(cfg, req.Engine, true)
	if err != nil {
		return "", err
	}

	sshPort := cfg.Port
	if sshPort <= 0 {
		sshPort = 22
	}

	script, err := buildFirewallToggleScript(engine, req.Enabled, sshPort)
	if err != nil {
		return "", err
	}

	out, err := d.pool.RunCommand(cfg, script, 25*time.Second)
	if err != nil {
		detail := strings.TrimSpace(out)
		if detail != "" {
			return "", fmt.Errorf("%s: %w", detail, err)
		}
		return "", err
	}

	d.invalidatePortsCache(cfg)
	if req.Enabled {
		return fmt.Sprintf("已开启 %s 防火墙（已自动确保放行 SSH 端口 %d/tcp）", engine, sshPort), nil
	}
	return fmt.Sprintf("已关闭 %s 防火墙", engine), nil
}

// ApplyFirewallPortRule 新增或移除防火墙出入站端口规则
func (d *Detector) ApplyFirewallPortRule(cfg config.ServerConfig, req FirewallPortRuleRequest) (string, error) {
	sshPort := cfg.Port
	if sshPort <= 0 {
		sshPort = 22
	}

	op := strings.ToLower(strings.TrimSpace(req.Operation))
	if op != "add" && op != "remove" {
		return "", fmt.Errorf("不支持的操作类型: %s", req.Operation)
	}

	engine, err := d.resolveControlEngine(cfg, req.Engine, false)
	if err != nil {
		return "", err
	}

	script, summaryDesc, err := buildFirewallRuleScript(engine, req, sshPort)
	if err != nil {
		return "", err
	}

	if req.EnableFirewall && op == "add" && (engine == "firewalld" || engine == "ufw") {
		toggleScript, tErr := buildFirewallToggleScript(engine, true, sshPort)
		if tErr != nil {
			return "", tErr
		}
		if out, runErr := d.pool.RunCommand(cfg, toggleScript, 25*time.Second); runErr != nil {
			detail := strings.TrimSpace(out)
			if detail != "" {
				return "", fmt.Errorf("开启防火墙失败: %s (%w)", detail, runErr)
			}
			return "", fmt.Errorf("开启防火墙失败: %w", runErr)
		}
	}

	out, err := d.pool.RunCommand(cfg, script, 20*time.Second)
	if err != nil {
		detail := strings.TrimSpace(out)
		if detail != "" {
			return "", fmt.Errorf("%s: %w", detail, err)
		}
		return "", err
	}

	d.invalidatePortsCache(cfg)
	if strings.Contains(out, "__OFFLINE_APPLIED__") {
		return summaryDesc + "（已写入永久配置，开启防火墙后生效）", nil
	}
	return summaryDesc, nil
}

func (d *Detector) invalidatePortsCache(cfg config.ServerConfig) {
	// 强制刷新一次最新状态以覆盖短时缓存并保证立即可见
	_, _ = d.InspectPorts(cfg, true)
}

func (d *Detector) resolveControlEngine(cfg config.ServerConfig, requested string, toggleOnly bool) (string, error) {
	reqEngine := strings.ToLower(strings.TrimSpace(requested))
	if reqEngine != "" {
		switch reqEngine {
		case "firewalld", "ufw":
			return reqEngine, nil
		case "iptables":
			if toggleOnly {
				return "", fmt.Errorf("iptables 无独立开关守护进程，且直接清空规则可能中断 Docker 容器网络，请在已安装 firewalld 或 ufw 的主机上开关防火墙")
			}
			return "iptables", nil
		default:
			return "", fmt.Errorf("不支持的防火墙引擎: %s", requested)
		}
	}

	report, err := d.InspectPorts(cfg, false)
	if err != nil {
		return "", err
	}
	fw := report.Firewall
	for _, cand := range append([]string{fw.Engine}, fw.AvailableEngines...) {
		if cand == "firewalld" || cand == "ufw" {
			return cand, nil
		}
	}
	if !toggleOnly && (fw.Engine == "iptables" || containsString(fw.AvailableEngines, "iptables")) {
		return "iptables", nil
	}
	if toggleOnly {
		return "", fmt.Errorf("未在目标主机检测到 firewalld 或 ufw 服务，暂不支持开关操作")
	}
	return "", fmt.Errorf("未检测到可管理的防火墙引擎 (firewalld / ufw / iptables)")
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func wrapPrivilegedScript(body string) string {
	return `set -e
SUDO=""
if [ "$(id -u)" -ne 0 ]; then
  if sudo -n true 2>/dev/null; then
    SUDO="sudo -n"
  else
    echo "权限不足: 当前 SSH 账号非 root 且未配置免密 sudo" >&2
    exit 1
  fi
fi
` + body
}

func buildFirewallToggleScript(engine string, enabled bool, sshPort int) (string, error) {
	if sshPort < 1 || sshPort > 65535 {
		sshPort = 22
	}
	switch engine {
	case "firewalld":
		if enabled {
			return wrapPrivilegedScript(fmt.Sprintf(`
if ! systemctl is-active firewalld >/dev/null 2>&1; then
  if command -v firewall-offline-cmd >/dev/null 2>&1; then
    $SUDO firewall-offline-cmd --add-port=%d/tcp >/dev/null 2>&1 || true
  fi
  $SUDO systemctl unmask firewalld >/dev/null 2>&1 || true
  $SUDO systemctl enable --now firewalld
fi
$SUDO firewall-cmd --permanent --add-port=%d/tcp >/dev/null
$SUDO firewall-cmd --reload >/dev/null
`, sshPort, sshPort)), nil
		}
		return wrapPrivilegedScript(`
$SUDO systemctl stop firewalld
$SUDO systemctl disable firewalld >/dev/null 2>&1 || true
`), nil

	case "ufw":
		if enabled {
			return wrapPrivilegedScript(fmt.Sprintf(`
$SUDO ufw allow %d/tcp >/dev/null
$SUDO ufw --force enable >/dev/null
`, sshPort)), nil
		}
		return wrapPrivilegedScript(`
$SUDO ufw disable >/dev/null
`), nil

	default:
		return "", fmt.Errorf("不支持通过总开关控制防火墙引擎: %s", engine)
	}
}

func validatePortSpec(raw string) (normalized string, start int, end int, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, 0, fmt.Errorf("端口不能为空")
	}
	s = strings.ReplaceAll(s, ":", "-")
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return "", 0, 0, fmt.Errorf("端口范围格式无效: %s", raw)
		}
		p1, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		p2, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if e1 != nil || e2 != nil || p1 < 1 || p2 > 65535 || p1 >= p2 {
			return "", 0, 0, fmt.Errorf("端口范围需满足 1 <= 起始 < 结束 <= 65535")
		}
		return fmt.Sprintf("%d-%d", p1, p2), p1, p2, nil
	}
	p, convErr := strconv.Atoi(s)
	if convErr != nil || p < 1 || p > 65535 {
		return "", 0, 0, fmt.Errorf("端口号必须在 1 ~ 65535 之间: %s", raw)
	}
	return strconv.Itoa(p), p, p, nil
}

func validateProtocols(raw string, allowAny bool) ([]string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		p = "tcp"
	}
	switch p {
	case "tcp":
		return []string{"tcp"}, nil
	case "udp":
		return []string{"udp"}, nil
	case "both":
		return []string{"tcp", "udp"}, nil
	case "any":
		if allowAny {
			return []string{"tcp", "udp"}, nil
		}
		return nil, fmt.Errorf("协议请选择 tcp、udp 或 both")
	default:
		return nil, fmt.Errorf("不支持的协议类型: %s", raw)
	}
}

func validateSourceOrTargetIP(raw string) (normalized string, isIPv6 bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "all") || strings.EqualFold(s, "anywhere") || s == "*" {
		return "", false, nil
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String(), ip.To4() == nil, nil
	}
	ip, ipNet, cidrErr := net.ParseCIDR(s)
	if cidrErr != nil || ipNet == nil {
		return "", false, fmt.Errorf("来源/目标地址格式非法，需为合法 IP 或 CIDR 网段: %s", raw)
	}
	return ipNet.String(), ip.To4() == nil, nil
}

func buildFirewallRuleScript(engine string, req FirewallPortRuleRequest, sshPort int) (script string, summary string, err error) {
	op := strings.ToLower(strings.TrimSpace(req.Operation))
	dir := strings.ToLower(strings.TrimSpace(req.Direction))
	if dir == "" {
		dir = "in"
	}
	if dir != "in" && dir != "out" {
		return "", "", fmt.Errorf("方向仅支持 in（入站）或 out（出站）")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "allow"
	}
	if action != "allow" && action != "deny" {
		return "", "", fmt.Errorf("规则动作仅支持 allow（放行）或 deny（拦截）")
	}

	svcName := strings.TrimSpace(req.ServiceName)
	if svcName == "" && strings.HasPrefix(strings.TrimSpace(req.Source), "service:") {
		svcName = strings.TrimPrefix(strings.TrimSpace(req.Source), "service:")
	}

	// 支持按 firewalld 服务名精确移除放行（如 service:http）
	if engine == "firewalld" && op == "remove" && svcName != "" {
		if !reSafeServiceName.MatchString(svcName) {
			return "", "", fmt.Errorf("非法防火墙服务名: %s", svcName)
		}
		if svcName == "ssh" && !req.ConfirmSSHLock {
			return "", "", fmt.Errorf("安全拦截: 移除 ssh 服务放行可能导致管理端口 %d 失联，请先确认风险", sshPort)
		}
		zone := resolveSafeZone(req.ZoneOrChain, "public")
		body := fmt.Sprintf(`
if systemctl is-active firewalld >/dev/null 2>&1 || $SUDO firewall-cmd --state >/dev/null 2>&1; then
  $SUDO firewall-cmd --zone=%s --permanent --remove-service=%s >/dev/null
  $SUDO firewall-cmd --reload >/dev/null
elif command -v firewall-offline-cmd >/dev/null 2>&1; then
  $SUDO firewall-offline-cmd --zone=%s --remove-service=%s >/dev/null
  echo "__OFFLINE_APPLIED__"
else
  echo "firewalld 未运行且无离线配置工具" >&2
  exit 1
fi
`, zone, svcName, zone, svcName)
		return wrapPrivilegedScript(body), fmt.Sprintf("已移除 firewalld 服务 %s 放行规则", svcName), nil
	}

	portNorm, startPort, endPort, err := validatePortSpec(req.PortSpec)
	if err != nil {
		return "", "", err
	}
	protos, err := validateProtocols(req.Protocol, op == "remove")
	if err != nil {
		return "", "", err
	}

	// 防自锁护栏：涉及当前 SSH 管理端口的移除或入站拦截需显式确认
	if !req.ConfirmSSHLock && dir == "in" && sshPort >= startPort && sshPort <= endPort {
		if op == "remove" || action == "deny" {
			return "", "", fmt.Errorf("安全拦截: 该操作涉及当前 SSH 管理端口 (%d)，可能立即导致远程断联；请确认后重试", sshPort)
		}
	}

	srcNorm := ""
	isIPv6 := false
	if svcName == "" {
		srcNorm, isIPv6, err = validateSourceOrTargetIP(req.Source)
		if err != nil {
			return "", "", err
		}
	}

	var cmds []string
	switch engine {
	case "firewalld":
		zone := resolveSafeZone(req.ZoneOrChain, "public")
		cmds = buildFirewalldRuleCmds(op, dir, action, zone, portNorm, protos, srcNorm, isIPv6)
		activeBlock := strings.Join(append(cmds, "$SUDO firewall-cmd --reload >/dev/null"), "\n  ")
		offlineCmds := make([]string, 0, len(cmds))
		for _, c := range cmds {
			oc := strings.ReplaceAll(c, "firewall-cmd ", "firewall-offline-cmd ")
			oc = strings.ReplaceAll(oc, " --permanent", "")
			offlineCmds = append(offlineCmds, oc)
		}
		offlineBlock := strings.Join(offlineCmds, "\n  ")
		body := fmt.Sprintf(`
if systemctl is-active firewalld >/dev/null 2>&1 || $SUDO firewall-cmd --state >/dev/null 2>&1; then
  %s
elif command -v firewall-offline-cmd >/dev/null 2>&1; then
  %s
  echo "__OFFLINE_APPLIED__"
else
  echo "firewalld 未运行且无离线配置工具" >&2
  exit 1
fi
`, activeBlock, offlineBlock)
		script = wrapPrivilegedScript(body)

	case "ufw":
		cmds = buildUFWRuleCmds(op, dir, action, portNorm, protos, srcNorm)
		script = wrapPrivilegedScript(strings.Join(cmds, "\n") + "\n")

	case "iptables":
		cmds = buildIPTablesRuleCmds(op, dir, action, portNorm, protos, srcNorm)
		script = wrapPrivilegedScript(strings.Join(cmds, "\n") + "\n")

	default:
		return "", "", fmt.Errorf("不支持的防火墙引擎: %s", engine)
	}

	dirLabel := "入站"
	if dir == "out" {
		dirLabel = "出站"
	}
	actLabel := "放行"
	if action == "deny" {
		actLabel = "拦截"
	}
	opVerb := "已添加"
	if op == "remove" {
		opVerb = "已移除"
	}
	return script, fmt.Sprintf("%s %s %s%s规则: %s/%s", opVerb, engine, dirLabel, actLabel, portNorm, strings.Join(protos, "+")), nil
}

func resolveSafeZone(raw string, fallback string) string {
	z := strings.TrimSpace(raw)
	if z == "" || strings.Contains(z, ":") {
		return fallback
	}
	if !reSafeZoneOrChain.MatchString(z) {
		return fallback
	}
	return z
}

func buildFirewalldRuleCmds(op, dir, action, zone, portNorm string, protos []string, srcNorm string, isIPv6 bool) []string {
	var cmds []string
	iptPort := strings.ReplaceAll(portNorm, "-", ":")

	if dir == "out" {
		target := "ACCEPT"
		if action == "deny" {
			target = "DROP"
		}
		flag := "--add-rule"
		if op == "remove" {
			flag = "--remove-rule"
		}
		family := "ipv4"
		if isIPv6 {
			family = "ipv6"
		}
		destOpt := ""
		if srcNorm != "" {
			destOpt = fmt.Sprintf(" -d %s", srcNorm)
		}
		for _, p := range protos {
			cmds = append(cmds, fmt.Sprintf("$SUDO firewall-cmd --permanent --direct %s %s filter OUTPUT 0 -p %s%s --dport %s -j %s >/dev/null",
				flag, family, p, destOpt, iptPort, target))
		}
		return cmds
	}

	// 入站规则：无限制源地址的放行直接用 --add-port / --remove-port
	if action == "allow" && srcNorm == "" {
		flag := "--add-port"
		if op == "remove" {
			flag = "--remove-port"
		}
		for _, p := range protos {
			cmds = append(cmds, fmt.Sprintf("$SUDO firewall-cmd --zone=%s --permanent %s=%s/%s >/dev/null", zone, flag, portNorm, p))
		}
		return cmds
	}

	// 入站带来源 IP 限制或入站拦截使用标准 rich rule
	flag := "--add-rich-rule"
	if op == "remove" {
		flag = "--remove-rich-rule"
	}
	family := "ipv4"
	if isIPv6 {
		family = "ipv6"
	}
	srcPart := ""
	if srcNorm != "" {
		srcPart = fmt.Sprintf(`source address="%s" `, srcNorm)
	}
	ruleAct := "accept"
	if action == "deny" {
		ruleAct = "drop"
	}
	for _, p := range protos {
		rule := fmt.Sprintf(`rule family="%s" %sport port="%s" protocol="%s" %s`, family, srcPart, portNorm, p, ruleAct)
		cmds = append(cmds, fmt.Sprintf("$SUDO firewall-cmd --zone=%s --permanent %s='%s' >/dev/null", zone, flag, rule))
	}
	return cmds
}

func buildUFWRuleCmds(op, dir, action, portNorm string, protos []string, srcNorm string) []string {
	var cmds []string
	ufwPort := strings.ReplaceAll(portNorm, "-", ":")
	prefix := "$SUDO ufw"
	if op == "remove" {
		prefix = "$SUDO ufw delete"
	}
	act := "allow"
	if action == "deny" {
		act = "deny"
	}

	for _, p := range protos {
		if dir == "out" {
			if srcNorm != "" {
				cmds = append(cmds, fmt.Sprintf("%s %s out to %s port %s proto %s >/dev/null", prefix, act, srcNorm, ufwPort, p))
			} else {
				cmds = append(cmds, fmt.Sprintf("%s %s out %s/%s >/dev/null", prefix, act, ufwPort, p))
			}
			continue
		}
		if srcNorm != "" {
			cmds = append(cmds, fmt.Sprintf("%s %s from %s to any port %s proto %s >/dev/null", prefix, act, srcNorm, ufwPort, p))
		} else {
			cmds = append(cmds, fmt.Sprintf("%s %s %s/%s >/dev/null", prefix, act, ufwPort, p))
		}
	}
	return cmds
}

func buildIPTablesRuleCmds(op, dir, action, portNorm string, protos []string, srcNorm string) []string {
	var cmds []string
	iptPort := strings.ReplaceAll(portNorm, "-", ":")
	chain := "INPUT"
	addrFlag := "-s"
	if dir == "out" {
		chain = "OUTPUT"
		addrFlag = "-d"
	}
	target := "ACCEPT"
	if action == "deny" {
		target = "DROP"
	}
	opFlag := "-I " + chain + " 1"
	if op == "remove" {
		opFlag = "-D " + chain
	}
	addrOpt := ""
	if srcNorm != "" {
		addrOpt = fmt.Sprintf(" %s %s", addrFlag, srcNorm)
	}
	for _, p := range protos {
		cmds = append(cmds, fmt.Sprintf("$SUDO iptables %s -p %s%s --dport %s -j %s", opFlag, p, addrOpt, iptPort, target))
	}
	return cmds
}

// ValidateFirewallPortRuleRequest 暴露校验逻辑供 API 层与测试复用
func ValidateFirewallPortRuleRequest(req FirewallPortRuleRequest, sshPort int) error {
	op := strings.ToLower(strings.TrimSpace(req.Operation))
	if op != "add" && op != "remove" {
		return fmt.Errorf("不支持的操作类型: %s", req.Operation)
	}
	eng := strings.ToLower(strings.TrimSpace(req.Engine))
	if eng == "" {
		eng = "firewalld"
	} else if eng != "firewalld" && eng != "ufw" && eng != "iptables" {
		return fmt.Errorf("不支持的防火墙引擎: %s", req.Engine)
	}
	_, _, err := buildFirewallRuleScript(eng, req, sshPort)
	return err
}
