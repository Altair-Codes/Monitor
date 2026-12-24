package detector

import (
	"testing"
)

func TestParsePortsInspectOutputCentOSFirewalldAndDocker(t *testing.T) {
	sample := `===TOOL===
ss
===LISTENING===
Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port
tcp   LISTEN 0      128    0.0.0.0:22         0.0.0.0:*         users:(("sshd",pid=1010,fd=3))
tcp   LISTEN 0      128    0.0.0.0:80         0.0.0.0:*         users:(("nginx",pid=2020,fd=6),("nginx",pid=2021,fd=6))
tcp   LISTEN 0      128    127.0.0.1:6379     0.0.0.0:*         users:(("redis-server",pid=3030,fd=7))
tcp   LISTEN 0      128    :::3306            :::*              users:(("docker-proxy",pid=4040,fd=4))
tcp   LISTEN 0      128    0.0.0.0:9090       0.0.0.0:*         users:(("prometheus",pid=5050,fd=5))
===CONN_STATES===
ESTAB	42
TIME-WAIT	18
CLOSE-WAIT	3
LISTEN	5
===CONNECTIONS===
tcp   ESTAB      0      0      10.0.0.10:22         192.168.1.50:55110   users:(("sshd",pid=1011,fd=3))
tcp   ESTAB      0      0      10.0.0.10:80         198.51.100.25:44012  users:(("nginx",pid=2021,fd=9))
tcp   CLOSE-WAIT 0      0      10.0.0.10:80         198.51.100.26:44019  users:(("nginx",pid=2021,fd=10))
tcp   ESTAB      0      0      10.0.0.10:49100      10.0.0.20:3306       users:(("java",pid=6060,fd=14))
tcp   ESTAB      0      0      10.0.0.10:49102      10.0.0.20:3306       users:(("java",pid=6060,fd=15))
tcp   TIME-WAIT  0      0      10.0.0.10:49105      93.184.216.34:443    users:(("java",pid=6060,fd=16))
tcp   ESTAB      0      0      127.0.0.1:49200      127.0.0.1:6379       users:(("java",pid=6060,fd=17))
===DOCKER===
abc123def	db-mysql	mysql:8.0	0.0.0.0:3306->3306/tcp, :::3306->3306/tcp	Up 5 days
===PROCS===
 1010 sshd            /usr/sbin/sshd -D
 2020 nginx           nginx: master process /usr/sbin/nginx -c /etc/nginx/nginx.conf
 3030 redis-server    /usr/bin/redis-server 127.0.0.1:6379
 6060 java            /usr/bin/java -Xmx2g -jar /opt/app/gateway.jar
===FW_META===
engine=firewalld
active=true
===FW_FIREWALLD===
public
  interfaces: eth0
---ALL_ZONES---
public (active)
  target: default
  icmp-block-inversion: no
  interfaces: eth0
  services: ssh http https
  ports: 8080/tcp 3300-3310/tcp
  rich rules:
---DIRECT---
ipv4 filter OUTPUT 0 -p tcp --dport 25 -j REJECT
===FW_UFW===
===FW_IPTABLES===
===END===`

	report := ParsePortsInspectOutput(sample)
	if report.ToolUsed != "ss" {
		t.Fatalf("expected ss tool, got %s", report.ToolUsed)
	}
	if report.Summary.ListeningTotal != 5 {
		t.Fatalf("expected 5 listening ports, got %d", report.Summary.ListeningTotal)
	}
	if report.Summary.PublicListening != 4 || report.Summary.LoopbackListening != 1 {
		t.Fatalf("unexpected exposure counts: public=%d loopback=%d", report.Summary.PublicListening, report.Summary.LoopbackListening)
	}
	if report.Summary.DockerMappedListening != 1 {
		t.Fatalf("expected 1 docker mapped port, got %d", report.Summary.DockerMappedListening)
	}
	if report.Summary.ActiveEstablished != 42 || report.Summary.TimeWaitCount != 18 || report.Summary.CloseWaitCount != 3 {
		t.Fatalf("unexpected state stats: %+v", report.Summary)
	}
	if report.Summary.InboundCount != 3 || report.Summary.OutboundCount != 4 {
		t.Fatalf("expected 3 inbound and 4 outbound, got inbound=%d outbound=%d", report.Summary.InboundCount, report.Summary.OutboundCount)
	}

	// 验证各个监听端口的容器关联与防火墙放行判断
	portMap := make(map[int]ListeningPortItem)
	for _, lp := range report.ListeningPorts {
		portMap[lp.Port] = lp
	}

	if portMap[22].FirewallStatus != "allowed" {
		t.Fatalf("port 22 should be allowed by ssh service, got %s (%s)", portMap[22].FirewallStatus, portMap[22].FirewallNote)
	}
	if portMap[80].FirewallStatus != "allowed" || portMap[80].EstablishedCount != 1 || portMap[80].TotalConnCount != 2 {
		t.Fatalf("unexpected port 80 item: %+v", portMap[80])
	}
	if portMap[3306].ContainerName != "db-mysql" || portMap[3306].FirewallStatus != "allowed" {
		t.Fatalf("port 3306 should bind db-mysql and match range 3300-3310: %+v", portMap[3306])
	}
	if portMap[6379].Exposure != "loopback" || portMap[6379].FirewallStatus != "allowed" {
		t.Fatalf("port 6379 should be loopback allowed: %+v", portMap[6379])
	}
	if portMap[9090].FirewallStatus != "blocked" {
		t.Fatalf("port 9090 is not opened in firewalld and should be blocked, got %s", portMap[9090].FirewallStatus)
	}

	// 验证出站目标聚合（10.0.0.20:3306 应该排第一，EstablishedCount=2）
	if len(report.OutboundTargets) != 3 {
		t.Fatalf("expected 3 aggregated outbound targets, got %d", len(report.OutboundTargets))
	}
	topOut := report.OutboundTargets[0]
	if topOut.RemoteAddress != "10.0.0.20" || topOut.RemotePort != 3306 || topOut.EstablishedCount != 2 || topOut.Scope != "lan" {
		t.Fatalf("unexpected top outbound target: %+v", topOut)
	}

	// 验证 firewalld direct 出站规则解析
	if !report.Firewall.Active || len(report.Firewall.OutboundRules) != 1 || report.Firewall.OutboundRules[0].Action != "deny" {
		t.Fatalf("unexpected firewall snapshot: %+v", report.Firewall)
	}

	// 验证通信作用域（wan vs lan vs loopback）
	var hasWAN, hasLAN, hasLoopback bool
	for _, c := range report.Connections {
		switch c.Scope {
		case "wan":
			hasWAN = true
		case "lan":
			hasLAN = true
		case "loopback":
			hasLoopback = true
		}
	}
	if !hasWAN || !hasLAN || !hasLoopback {
		t.Fatalf("expected wan/lan/loopback scopes all present, got wan=%v lan=%v loopback=%v", hasWAN, hasLAN, hasLoopback)
	}
}

func TestParsePortsInspectOutputNetstatUFWAndNonRoot(t *testing.T) {
	ufwSample := `===TOOL===
netstat
===LISTENING===
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:22              0.0.0.0:*               LISTEN      880/sshd
tcp        0      0 0.0.0.0:8443            0.0.0.0:*               LISTEN      990/node
===CONN_STATES===
===CONNECTIONS===
tcp        0      0 172.16.0.5:8443         203.0.113.10:51234      ESTABLISHED 990/node
tcp        0      0 172.16.0.5:41000        1.1.1.1:443             ESTABLISHED 990/node
===DOCKER===
===PROCS===
===FW_META===
engine=ufw
active=true
===FW_FIREWALLD===
===FW_UFW===
Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW IN    Anywhere
8443/tcp                   ALLOW IN    Anywhere
25/tcp                     DENY OUT    Anywhere
===FW_IPTABLES===
===END===`

	report := ParsePortsInspectOutput(ufwSample)
	if report.ToolUsed != "netstat" {
		t.Fatalf("expected netstat tool, got %s", report.ToolUsed)
	}
	if report.Firewall.Engine != "ufw" || !report.Firewall.Active {
		t.Fatalf("expected active ufw, got %+v", report.Firewall)
	}
	if len(report.Firewall.AllowedPorts) != 2 || len(report.Firewall.OutboundRules) != 1 {
		t.Fatalf("unexpected ufw parsed rules: in=%d out=%d", len(report.Firewall.AllowedPorts), len(report.Firewall.OutboundRules))
	}
	if report.Firewall.OutboundRules[0].PortSpec != "25" || report.Firewall.OutboundRules[0].Action != "deny" {
		t.Fatalf("unexpected ufw outbound rule: %+v", report.Firewall.OutboundRules[0])
	}
	for _, lp := range report.ListeningPorts {
		if lp.FirewallStatus != "allowed" {
			t.Fatalf("port %d should be allowed by ufw: %+v", lp.Port, lp)
		}
	}
	if len(report.Connections) != 2 || report.Summary.InboundCount != 1 || report.Summary.OutboundCount != 1 {
		t.Fatalf("unexpected netstat connections: %+v", report.Connections)
	}

	// 测试非 root 账号无权读取防火墙规则时的友好降级
	permDeniedSample := `===TOOL===
ss
===LISTENING===
tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:*
===CONN_STATES===
ESTAB	1
===CONNECTIONS===
===DOCKER===
===PROCS===
===FW_META===
engine=none
active=false
===FW_UFW===
ERROR: You need to be root to run this script
===FW_IPTABLES===
__IPT_PERM_DENIED__
===END===`

	denied := ParsePortsInspectOutput(permDeniedSample)
	if !denied.Firewall.PermissionDenied {
		t.Fatalf("expected PermissionDenied=true, got %+v", denied.Firewall)
	}
	if len(denied.ListeningPorts) != 1 || denied.ListeningPorts[0].FirewallStatus != "unknown" {
		t.Fatalf("expected listening port unknown firewall status on permission denied: %+v", denied.ListeningPorts)
	}
}

func TestParseIPTablesMultiPortAndRange(t *testing.T) {
	iptSample := `===TOOL===
ss
===LISTENING===
tcp LISTEN 0 128 0.0.0.0:443 0.0.0.0:*
tcp LISTEN 0 128 0.0.0.0:8005 0.0.0.0:*
tcp LISTEN 0 128 0.0.0.0:9999 0.0.0.0:*
===FW_META===
engine=none
active=false
===FW_IPTABLES===
-P INPUT DROP
-P OUTPUT ACCEPT
-A INPUT -p tcp -m multiport --dports 80,443 -j ACCEPT
-A INPUT -p tcp --dport 8000:8010 -j ACCEPT
-A OUTPUT -p tcp --dport 23 -j REJECT
===END===`

	report := ParsePortsInspectOutput(iptSample)
	if report.Firewall.Engine != "iptables" || !report.Firewall.Active {
		t.Fatalf("expected active iptables, got %+v", report.Firewall)
	}
	pm := make(map[int]ListeningPortItem)
	for _, lp := range report.ListeningPorts {
		pm[lp.Port] = lp
	}
	if pm[443].FirewallStatus != "allowed" || pm[8005].FirewallStatus != "allowed" || pm[9999].FirewallStatus != "blocked" {
		t.Fatalf("unexpected iptables firewall statuses: 443=%s 8005=%s 9999=%s",
			pm[443].FirewallStatus, pm[8005].FirewallStatus, pm[9999].FirewallStatus)
	}
	if len(report.Firewall.OutboundRules) != 1 || report.Firewall.OutboundRules[0].Action != "deny" {
		t.Fatalf("expected 1 outbound deny rule, got %+v", report.Firewall.OutboundRules)
	}
}

func TestParsePortsInspectOutputJenkinsServiceHint(t *testing.T) {
	sample := `===TOOL===
ss
===LISTENING===
Netid State  Recv-Q Send-Q Local Address:Port Peer Address:Port
tcp   LISTEN 0      50     0.0.0.0:8080       0.0.0.0:*   users:(("java",pid=7001,fd=8))
tcp   LISTEN 0      50     0.0.0.0:50000      0.0.0.0:*   users:(("java",pid=7001,fd=9))
===CONN_STATES===
LISTEN	2
===CONNECTIONS===
===DOCKER===
===PROCS===
 7001 java   /usr/bin/java -DJENKINS_HOME=/var/lib/jenkins -jar /usr/share/java/jenkins.war --httpPort=8080
===FW_META===
engine=none
active=false
===END===`

	report := ParsePortsInspectOutput(sample)
	pm := make(map[int]ListeningPortItem)
	for _, lp := range report.ListeningPorts {
		pm[lp.Port] = lp
	}
	if pm[8080].ServiceHint != "Jenkins" {
		t.Fatalf("expected port 8080 hint Jenkins, got %q", pm[8080].ServiceHint)
	}
	if pm[50000].ServiceHint != "Jenkins Agent" {
		t.Fatalf("expected port 50000 hint Jenkins Agent, got %q", pm[50000].ServiceHint)
	}
}
