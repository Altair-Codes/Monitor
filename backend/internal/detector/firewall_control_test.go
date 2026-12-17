package detector

import (
	"strings"
	"testing"
)

func TestBuildFirewallToggleScriptProtectsSSH(t *testing.T) {
	fdEnable, err := buildFirewallToggleScript("firewalld", true, 2222)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(fdEnable, "add-port=2222/tcp") || !strings.Contains(fdEnable, "systemctl enable --now firewalld") {
		t.Fatalf("firewalld enable script missing SSH protection or start command:\n%s", fdEnable)
	}

	fdDisable, err := buildFirewallToggleScript("firewalld", false, 2222)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(fdDisable, "systemctl stop firewalld") {
		t.Fatalf("firewalld disable script missing stop command:\n%s", fdDisable)
	}

	ufwEnable, err := buildFirewallToggleScript("ufw", true, 22022)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(ufwEnable, "ufw allow 22022/tcp") || !strings.Contains(ufwEnable, "ufw --force enable") {
		t.Fatalf("ufw enable script missing SSH protection:\n%s", ufwEnable)
	}

	if _, err := buildFirewallToggleScript("iptables", true, 22); err == nil {
		t.Fatalf("expected iptables toggle to be rejected to protect docker rules")
	}
}

func TestBuildFirewallRuleScriptAndValidation(t *testing.T) {
	// 1. 合法入站放行端口范围（tcp + udp）
	script, summary, err := buildFirewallRuleScript("firewalld", FirewallPortRuleRequest{
		Operation:   "add",
		PortSpec:    "8000-8010",
		Protocol:    "both",
		Direction:   "in",
		Action:      "allow",
		ZoneOrChain: "public",
	}, 22)
	if err != nil {
		t.Fatalf("unexpected validation failure: %v", err)
	}
	if !strings.Contains(script, "--add-port=8000-8010/tcp") || !strings.Contains(script, "--add-port=8000-8010/udp") {
		t.Fatalf("expected both tcp and udp commands, got:\n%s", script)
	}
	if !strings.Contains(summary, "8000-8010/tcp+udp") {
		t.Fatalf("unexpected summary: %s", summary)
	}

	// 2. 出站拦截命令（direct OUTPUT + 冒号端口范围）
	outScript, _, err := buildFirewallRuleScript("firewalld", FirewallPortRuleRequest{
		Operation: "add",
		PortSpec:  "25",
		Protocol:  "tcp",
		Direction: "out",
		Action:    "deny",
	}, 22)
	if err != nil {
		t.Fatalf("unexpected outbound script error: %v", err)
	}
	if !strings.Contains(outScript, "--direct --add-rule ipv4 filter OUTPUT 0 -p tcp --dport 25 -j DROP") {
		t.Fatalf("unexpected outbound direct command:\n%s", outScript)
	}

	// 3. UFW 出入站及 CIDR 限制
	ufwScript, _, err := buildFirewallRuleScript("ufw", FirewallPortRuleRequest{
		Operation: "add",
		PortSpec:  "3306",
		Protocol:  "tcp",
		Direction: "in",
		Action:    "allow",
		Source:    "10.0.0.0/24",
	}, 22)
	if err != nil {
		t.Fatalf("unexpected ufw script error: %v", err)
	}
	if !strings.Contains(ufwScript, "ufw allow from 10.0.0.0/24 to any port 3306 proto tcp") {
		t.Fatalf("unexpected ufw CIDR command:\n%s", ufwScript)
	}

	// 4. IPTables 规则删除与范围端口冒号转换
	iptScript, _, err := buildFirewallRuleScript("iptables", FirewallPortRuleRequest{
		Operation: "remove",
		PortSpec:  "9000-9010",
		Protocol:  "tcp",
		Direction: "in",
		Action:    "allow",
	}, 22)
	if err != nil {
		t.Fatalf("unexpected iptables script error: %v", err)
	}
	if !strings.Contains(iptScript, "iptables -D INPUT -p tcp --dport 9000:9010 -j ACCEPT") {
		t.Fatalf("unexpected iptables remove command:\n%s", iptScript)
	}

	// 5. 防 SSH 自锁拦截
	if _, _, err := buildFirewallRuleScript("firewalld", FirewallPortRuleRequest{
		Operation: "remove",
		PortSpec:  "22",
		Protocol:  "tcp",
		Direction: "in",
		Action:    "allow",
	}, 22); err == nil {
		t.Fatalf("expected SSH port removal without confirmSshLock to fail")
	}

	// 6. 防命令注入拦截
	for _, bad := range []FirewallPortRuleRequest{
		{Operation: "add", PortSpec: "80; rm -rf /", Protocol: "tcp", Direction: "in", Action: "allow"},
		{Operation: "add", PortSpec: "99999", Protocol: "tcp", Direction: "in", Action: "allow"},
		{Operation: "add", PortSpec: "80", Protocol: "icmp", Direction: "in", Action: "allow"},
		{Operation: "add", PortSpec: "80", Protocol: "tcp", Direction: "in", Action: "allow", Source: "1.2.3.4 && id"},
	} {
		if err := ValidateFirewallPortRuleRequest(bad, 22); err == nil {
			t.Fatalf("expected injection/invalid input to be rejected: %+v", bad)
		}
	}
}

func TestParseInactiveFirewalldStillManageableAndLoadsOffline(t *testing.T) {
	sample := `===TOOL===
ss
===LISTENING===
tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:* users:(("sshd",pid=100,fd=3))
===FW_META===
engine=firewalld
active=false
available=firewalld,iptables
===FW_FIREWALLD===
---OFFLINE_ZONE---
public
---ALL_ZONES---
public
  target: default
  services: ssh
  ports: 8080/tcp
===END===`

	report := ParsePortsInspectOutput(sample)
	if report.Firewall.Engine != "firewalld" || report.Firewall.Active || !report.Firewall.Manageable {
		t.Fatalf("expected inactive manageable firewalld, got: %+v", report.Firewall)
	}
	if report.Firewall.ActiveZone != "public" || len(report.Firewall.AllowedPorts) != 2 {
		t.Fatalf("expected offline zone and 2 rules loaded, got: %+v", report.Firewall)
	}
	if len(report.ListeningPorts) != 1 || report.ListeningPorts[0].FirewallStatus != "inactive" {
		t.Fatalf("expected inactive listening port note, got: %+v", report.ListeningPorts)
	}
}
