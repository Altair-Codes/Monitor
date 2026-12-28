package detector

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestParseDetectOutputBaotaServices(t *testing.T) {
	raw := `===PORTS===
tcp   LISTEN 0      511          0.0.0.0:80        0.0.0.0:*    users:(("nginx",pid=1012,fd=6))
tcp   LISTEN 0      511          0.0.0.0:443       0.0.0.0:*    users:(("nginx",pid=1012,fd=7))
tcp   LISTEN 0      128        127.0.0.1:3306      0.0.0.0:*    users:(("mysqld",pid=2048,fd=21))
tcp   LISTEN 0      511        127.0.0.1:6379      0.0.0.0:*    users:(("redis-server",pid=3077,fd=6))
tcp   LISTEN 0      1024       127.0.0.1:11211     0.0.0.0:*    users:(("memcached",pid=4099,fd=9))
===DOCKER===
===PROCS===
 1012 nginx           nginx: master process /www/server/nginx/sbin/nginx -c /www/server/nginx/conf/nginx.conf
 2048 mysqld          /www/server/mysql/bin/mysqld --defaults-file=/etc/my.cnf
 3077 redis-server    /www/server/redis/src/redis-server 127.0.0.1:6379
 4099 memcached       /www/server/memcached/bin/memcached -p 11211 -u root
===VERSIONS===
nginx version: nginx/1.24.0
/www/server/mysql/bin/mysqld  Ver 8.0.36 for Linux on x86_64 (Source distribution)
Redis server v=7.2.4 sha=00000000:0 malloc=jemalloc bits=64
===END===`

	list := ParseDetectOutput(raw)
	if len(list) != 4 {
		t.Fatalf("expected 4 baota middlewares, got %d: %+v", len(list), list)
	}

	byType := make(map[string]MiddlewareInfo, len(list))
	for _, m := range list {
		byType[m.Type] = m
	}

	ngx := byType["nginx"]
	if ngx.Source != "baota" || ngx.InstallDir != "/www/server/nginx" || ngx.Ports != "80, 443" {
		t.Fatalf("unexpected baota nginx info: %+v", ngx)
	}
	if ngx.Version != "nginx/1.24.0" {
		t.Fatalf("expected nginx version, got %q", ngx.Version)
	}

	my := byType["mysql"]
	if my.Source != "baota" || my.InstallDir != "/www/server/mysql" || my.Port != 3306 {
		t.Fatalf("unexpected baota mysql info: %+v", my)
	}

	rd := byType["redis"]
	if rd.Source != "baota" || rd.InstallDir != "/www/server/redis" || rd.Port != 6379 {
		t.Fatalf("unexpected baota redis info: %+v", rd)
	}

	mc := byType["memcached"]
	if mc.Source != "baota" || mc.InstallDir != "/www/server/memcached" || mc.Port != 11211 {
		t.Fatalf("unexpected baota memcached info: %+v", mc)
	}
}

func TestParseNginxConfigsOutputBaotaGrouping(t *testing.T) {
	raw := `===NGINX_TEST===
nginx: the configuration file /www/server/nginx/conf/nginx.conf syntax is ok
nginx: configuration file /www/server/nginx/conf/nginx.conf test is successful
===NGINX_FILES===
-rw-r--r-- 1 root root 3.1K Dec  4 10:00 /www/server/nginx/conf/nginx.conf
-rw-r--r-- 1 root root 1.8K Dec  4 10:02 /www/server/panel/vhost/nginx/shop.example.conf
-rw-r--r-- 1 root root 420B Dec  4 10:05 /www/server/panel/vhost/rewrite/shop.example.conf
===END===`

	res := ParseNginxConfigsOutput(raw)
	if !res.Syntax.Ok || res.MainConfig != "/www/server/nginx/conf/nginx.conf" {
		t.Fatalf("unexpected nginx syntax/main: %+v", res)
	}
	if res.TotalFiles != 3 {
		t.Fatalf("expected 3 config files, got %d", res.TotalFiles)
	}
	if res.Files[0].Group != "主配置文件" {
		t.Fatalf("expected main config sorted first, got %q", res.Files[0].Group)
	}
	if res.Files[1].Group != "宝塔站点配置 (vhost)" {
		t.Fatalf("expected baota vhost second, got %q", res.Files[1].Group)
	}
	if res.Files[2].Group != "宝塔伪静态 (rewrite)" {
		t.Fatalf("expected baota rewrite third, got %q", res.Files[2].Group)
	}
}

func TestSecurityPathValidationAndBypassPrevention(t *testing.T) {
	// 1. Nginx 配置路径拦截 /etc/shadow、前缀碰撞、非 .conf、路径穿越
	badNginx := []string{
		"/etc/shadow",
		"/etc/passwd",
		"/etc/nginx-evil/hack.conf",
		"/www/server/panel/vhost/nginx/../../shadow.conf",
		"/www/server/nginx/sbin/nginx",
		"relative/nginx.conf",
		"/etc/nginx/evil\x00.conf",
	}
	for _, p := range badNginx {
		if _, err := ValidateNginxConfigPath(p); err == nil {
			t.Fatalf("expected ValidateNginxConfigPath(%q) rejected", p)
		}
	}

	goodNginx := []string{
		"/etc/nginx/nginx.conf",
		"/www/server/nginx/conf/nginx.conf",
		"/www/server/panel/vhost/nginx/0.default.conf",
		"/www/server/panel/vhost/rewrite/demo.conf",
	}
	for _, p := range goodNginx {
		if _, err := ValidateNginxConfigPath(p); err != nil {
			t.Fatalf("expected ValidateNginxConfigPath(%q) allowed, got: %v", p, err)
		}
	}

	// 2. HostLogs 路径拦截非日志后缀、前缀碰撞、数据目录密码文件
	badLogs := []string{
		"/www/server/data/ibdata1",
		"/www/server/data/my.cnf",
		"/data/app/configs/servers.json",
		"/www/wwwlogs-evil/a.log",
		"/var/log/../../etc/shadow.log",
		"/etc/passwd",
	}
	for _, p := range badLogs {
		if _, err := ValidateHostLogPath(p); err == nil {
			t.Fatalf("expected ValidateHostLogPath(%q) rejected", p)
		}
	}

	goodLogs := []string{
		"/www/wwwlogs/shop.log",
		"/www/wwwlogs/shop.error.log.1",
		"/www/server/data/mysql-bin.err",
		"/var/log/nginx/access.log",
	}
	for _, p := range goodLogs {
		if _, err := ValidateHostLogPath(p); err != nil {
			t.Fatalf("expected ValidateHostLogPath(%q) allowed, got: %v", p, err)
		}
	}
}

func TestDetectorConcurrentParseStress(t *testing.T) {
	raw := `===PORTS===
tcp LISTEN 0 511 0.0.0.0:80 0.0.0.0:* users:(("nginx",pid=101,fd=6))
tcp LISTEN 0 128 127.0.0.1:3306 0.0.0.0:* users:(("mysqld",pid=202,fd=12))
===DOCKER===
===PROCS===
 101 nginx /www/server/nginx/sbin/nginx -c /www/server/nginx/conf/nginx.conf
 202 mysqld /www/server/mysql/bin/mysqld --port=3306
===VERSIONS===
nginx version: nginx/1.24.0
===END===`

	const workers = 24
	const iters = 50
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				res := ParseDetectOutput(raw)
				if len(res) != 2 {
					errCh <- fmt.Errorf("expected 2 results, got %d", len(res))
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func TestParseDetectOutputBaotaAndEdgeCases(t *testing.T) {
	// 场景1：Docker Nginx 与 宝塔宿主机 Nginx（worker argv 被改写 + 仅通过 PROC_EXES 与多 PID 识别）共存
	rawCoexist := `===PORTS===
tcp LISTEN 0 511 0.0.0.0:80 0.0.0.0:* users:(("nginx",pid=102,fd=6),("nginx",pid=101,fd=6))
tcp LISTEN 0 511 [::]:443 [::]:* users:(("nginx",pid=102,fd=7))
tcp LISTEN 0 511 0.0.0.0:8080 0.0.0.0:* users:(("docker-proxy",pid=900,fd=4))
===DOCKER===
abc123456789	edge-nginx	nginx:1.25-alpine	0.0.0.0:8080->80/tcp	Up 2 days
===PROCS===
 101 nginx nginx: master process /www/server/nginx/sbin/nginx -c /www/server/nginx/conf/nginx.conf
 102 nginx nginx: worker process
===PROC_EXES===
101	/www/server/nginx/sbin/nginx
102	/www/server/nginx/sbin/nginx
===VERSIONS===
nginx version: nginx/1.24.0
===END===`

	res1 := ParseDetectOutput(rawCoexist)
	var dockerNgx, hostNgx *MiddlewareInfo
	for i := range res1 {
		if res1[i].Type == "nginx" && res1[i].DeployMode == "docker" {
			dockerNgx = &res1[i]
		}
		if res1[i].Type == "nginx" && res1[i].DeployMode == "host" {
			hostNgx = &res1[i]
		}
	}
	if dockerNgx == nil {
		t.Fatalf("expected docker nginx card, got %+v", res1)
	}
	if hostNgx == nil {
		t.Fatalf("expected baota host nginx card alongside docker nginx, got %+v", res1)
	}
	if hostNgx.Source != "baota" || hostNgx.InstallDir != "/www/server/nginx" {
		t.Fatalf("expected baota host nginx metadata, got source=%q installDir=%q", hostNgx.Source, hostNgx.InstallDir)
	}
	if !strings.Contains(hostNgx.Ports, "80") || !strings.Contains(hostNgx.Ports, "443") {
		t.Fatalf("expected aggregated 80 and 443 ports on host nginx, got %q", hostNgx.Ports)
	}

	// 场景2：非 root 用户执行 ss -tulpn 无 users:(...) PID 信息，依赖 PROCS + PROC_EXES 兜底识别宝塔 Nginx/MySQL/Redis
	rawNonRoot := `===PORTS===
tcp LISTEN 0 511 *:80 *:*
tcp LISTEN 0 511 [::]:443 [::]:*
tcp LISTEN 0 128 127.0.0.1:3306 0.0.0.0:*
tcp LISTEN 0 128 [::1]:6379 [::]:*
===DOCKER===
===PROCS===
 201 nginx nginx: master process /www/server/nginx/sbin/nginx -c /www/server/nginx/conf/nginx.conf
 202 mysqld /www/server/mysql/bin/mysqld --datadir=/www/server/data --port=3306
 203 redis-server /www/server/redis/src/redis-server 127.0.0.1:6379
===PROC_EXES===
201	/www/server/nginx/sbin/nginx
202	/www/server/mysql/bin/mysqld
203	/www/server/redis/src/redis-server
===VERSIONS===
nginx version: nginx/1.24.0
===END===`

	res2 := ParseDetectOutput(rawNonRoot)
	found := make(map[string]MiddlewareInfo)
	for _, m := range res2 {
		found[m.Type] = m
	}
	for _, typ := range []string{"nginx", "mysql", "redis"} {
		m, ok := found[typ]
		if !ok {
			t.Fatalf("expected %s to be detected in non-root ss mode, got %+v", typ, res2)
		}
		if m.Source != "baota" {
			t.Fatalf("expected %s to have source=baota, got %+v", typ, m)
		}
	}
	if !strings.Contains(found["nginx"].Ports, "80") || !strings.Contains(found["nginx"].Ports, "443") {
		t.Fatalf("expected non-root host nginx to claim ports 80/443, got %q", found["nginx"].Ports)
	}
}

func TestParseDetectOutputJenkinsModesAndNoFalsePositive(t *testing.T) {
	// 1. Docker Jenkins 容器识别
	dockerRaw := `===PORTS===
tcp   LISTEN 0      128    0.0.0.0:8080   0.0.0.0:*   users:(("docker-proxy",pid=510,fd=4))
===DOCKER===
112233aabbcc	ci-jenkins	jenkins/jenkins:lts-jdk17	0.0.0.0:8080->8080/tcp, 0.0.0.0:50000->50000/tcp	Up 2 days
===PROCS===
===VERSIONS===
===END===`
	dockerList := ParseDetectOutput(dockerRaw)
	if len(dockerList) != 1 || dockerList[0].Type != "jenkins" || dockerList[0].DeployMode != "docker" || dockerList[0].Port != 8080 {
		t.Fatalf("expected docker jenkins card, got %+v", dockerList)
	}
	if dockerList[0].Version != "lts-jdk17" {
		t.Fatalf("expected docker jenkins version lts-jdk17, got %q", dockerList[0].Version)
	}

	// 2. 宿主机 Jenkins java -jar jenkins.war 识别 + 版本与安装目录提取
	hostRaw := `===PORTS===
tcp   LISTEN 0      50     :::8080   :::*   users:(("java",pid=881,fd=12))
===DOCKER===
===PROCS===
 881 java   /usr/bin/java -DJENKINS_HOME=/var/lib/jenkins -jar /usr/share/java/jenkins.war --httpPort=8080
===VERSIONS===
jenkins version: 2.462.3
===END===`
	hostList := ParseDetectOutput(hostRaw)
	if len(hostList) != 1 || hostList[0].Type != "jenkins" || hostList[0].DeployMode != "host" {
		t.Fatalf("expected host jenkins card, got %+v", hostList)
	}
	if hostList[0].InstallDir != "/var/lib/jenkins" || hostList[0].Version != "2.462.3" || hostList[0].Port != 8080 {
		t.Fatalf("unexpected host jenkins fields: %+v", hostList[0])
	}

	// 3. 普通 Java 应用占用 8080 不误判为 Jenkins
	nonJenkinsRaw := `===PORTS===
tcp   LISTEN 0      128    0.0.0.0:8080   0.0.0.0:*   users:(("java",pid=992,fd=12))
===DOCKER===
===PROCS===
 992 java   /usr/bin/java -jar /opt/app/demo.jar --server.port=8080
===VERSIONS===
===END===`
	if list := ParseDetectOutput(nonJenkinsRaw); len(list) != 0 {
		t.Fatalf("expected no false positive for demo.jar on 8080, got %+v", list)
	}

	// 4. 非 root ss 无 PID 场景下兜底识别宿主机 jenkins.war 并提取 --httpPort
	fallbackRaw := `===PORTS===
tcp   LISTEN 0      50     0.0.0.0:8089   0.0.0.0:*
===DOCKER===
===PROCS===
 777 java   /usr/bin/java -jar /usr/share/java/jenkins.war --httpPort=8089
===VERSIONS===
===END===`
	fallbackList := ParseDetectOutput(fallbackRaw)
	if len(fallbackList) != 1 || fallbackList[0].Type != "jenkins" || fallbackList[0].Port != 8089 || fallbackList[0].InstallDir != "/usr/share/java" {
		t.Fatalf("expected fallback host jenkins on 8089, got %+v", fallbackList)
	}
}

func TestParseDetectOutputAppStoreNewSignaturesAndNoFalsePositive(t *testing.T) {
	dockerRaw := `===PORTS===
tcp LISTEN 0 128 0.0.0.0:3000 0.0.0.0:* users:(("docker-proxy",pid=501,fd=4))
tcp LISTEN 0 128 0.0.0.0:9443 0.0.0.0:* users:(("docker-proxy",pid=502,fd=4))
tcp LISTEN 0 128 0.0.0.0:9090 0.0.0.0:* users:(("docker-proxy",pid=503,fd=4))
tcp LISTEN 0 128 0.0.0.0:3001 0.0.0.0:* users:(("docker-proxy",pid=504,fd=4))
tcp LISTEN 0 128 0.0.0.0:80 0.0.0.0:* users:(("docker-proxy",pid=505,fd=4))
===DOCKER===
111111111111	gitea	gitea/gitea:1.22	0.0.0.0:3000->3000/tcp, 0.0.0.0:2222->22/tcp	Up 1 day
222222222222	portainer	portainer/portainer-ce:lts	0.0.0.0:9443->9443/tcp, 0.0.0.0:9000->9000/tcp	Up 1 day
333333333333	grafana	grafana/grafana-oss:11.3.0	0.0.0.0:3300->3000/tcp	Up 1 day
444444444444	prometheus	prom/prometheus:v2.55.1	0.0.0.0:9090->9090/tcp	Up 1 day
555555555555	uptime-kuma	louislam/uptime-kuma:1	0.0.0.0:3001->3001/tcp	Up 1 day
666666666666	caddy	caddy:2-alpine	0.0.0.0:80->80/tcp, 0.0.0.0:443->443/tcp	Up 1 day
===PROCS===
===VERSIONS===
===END===`

	list := ParseDetectOutput(dockerRaw)
	found := make(map[string]MiddlewareInfo)
	for _, m := range list {
		found[m.Type] = m
	}
	for _, typ := range []string{"gitea", "portainer", "grafana", "prometheus", "uptime-kuma", "caddy"} {
		if _, ok := found[typ]; !ok {
			t.Fatalf("expected docker service %q detected, got %+v", typ, list)
		}
	}

	// 普通 node 进程监听 3000 不应误判为 gitea 或 grafana；prometheus 原生进程应可被识别
	hostRaw := `===PORTS===
tcp LISTEN 0 128 0.0.0.0:3000 0.0.0.0:* users:(("node",pid=810,fd=12))
tcp LISTEN 0 128 0.0.0.0:9090 0.0.0.0:* users:(("prometheus",pid=811,fd=12))
===DOCKER===
===PROCS===
 810 node /usr/bin/node /srv/web/app.js
 811 prometheus /usr/local/bin/prometheus --config.file=/etc/prometheus/prometheus.yml
===VERSIONS===
===END===`

	hostList := ParseDetectOutput(hostRaw)
	if len(hostList) != 1 || hostList[0].Type != "prometheus" || hostList[0].DeployMode != "host" {
		t.Fatalf("expected only host prometheus (no false positive for node on 3000), got %+v", hostList)
	}
}
