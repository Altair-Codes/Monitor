package appstore

import (
	"strings"
	"testing"
	"time"

	"monitor-server/internal/config"
)

func TestValidateAndBuildInstallPlanAllTemplatesAndMasking(t *testing.T) {
	catalog := GetCatalog()
	if len(catalog) != 22 {
		t.Fatalf("expected 22 catalog apps, got %d", len(catalog))
	}

	for _, tpl := range catalog {
		for _, mode := range tpl.DeployModes {
			params := make(map[string]string)
			for _, f := range tpl.Fields {
				if f.Required {
					switch f.Type {
					case "password":
						params[f.Key] = "SuperSecret#123"
					case "select":
						if f.DefaultValue != "" {
							params[f.Key] = f.DefaultValue
						} else if len(f.Options) > 0 {
							params[f.Key] = f.Options[0].Value
						}
					default:
						if f.DefaultValue != "" {
							params[f.Key] = f.DefaultValue
						} else {
							params[f.Key] = "admin"
						}
					}
				} else if f.Type == "password" && (tpl.ID == "redis" || tpl.ID == "elasticsearch") {
					params[f.Key] = "SuperSecret#123"
				}
			}
			plan, err := ValidateAndBuildInstallPlan(22, InstallRequest{
				AppID:         tpl.ID,
				DeployMode:    mode,
				ContainerName: tpl.DefaultContainerName,
				Image:         tpl.DefaultImage,
				Port:          tpl.DefaultPort,
				SecondaryPort: tpl.SecondaryPort,
				DataDir:       tpl.DefaultDataDir,
				MemoryLimit:   tpl.DefaultMemoryLimit,
				Params:        params,
			})
			if err != nil {
				t.Fatalf("template %s (mode=%s) failed validation: %v", tpl.ID, mode, err)
			}
			if strings.Contains(plan.PreviewScript, "SuperSecret#123") {
				t.Fatalf("template %s (mode=%s) leaked secret into previewScript: %s", tpl.ID, mode, plan.PreviewScript)
			}
			if tpl.NoPort && (plan.Port != 0 || plan.SecondaryPort != 0) {
				t.Fatalf("noPort template %s should keep port=0, got %d/%d", tpl.ID, plan.Port, plan.SecondaryPort)
			}
			if plan.ExpectedPhrase != "INSTALL "+tpl.ID {
				t.Fatalf("unexpected expectedPhrase for %s: %q", tpl.ID, plan.ExpectedPhrase)
			}
		}
	}
}

func TestValidateAndBuildDockerEngineMirrors(t *testing.T) {
	for _, tc := range []struct {
		mirror string
		expect string
	}{
		{"aliyun", "mirrors.aliyun.com/docker-ce/linux"},
		{"tsinghua", "mirrors.tuna.tsinghua.edu.cn/docker-ce/linux"},
		{"official", "download.docker.com/linux"},
	} {
		plan, err := ValidateAndBuildInstallPlan(22, InstallRequest{
			AppID:      "docker",
			DeployMode: "host",
			Params: map[string]string{
				"mirrorSource":    tc.mirror,
				"registryMirrors": "https://docker.m.daocloud.io, https://mirror.ccs.tencentyun.com",
			},
		})
		if err != nil {
			t.Fatalf("docker mirror %s failed: %v", tc.mirror, err)
		}
		if !strings.Contains(plan.ExecScript, tc.expect) {
			t.Fatalf("docker mirror %s script missing %q", tc.mirror, tc.expect)
		}
		if !strings.Contains(plan.ExecScript, "daemon.json.bak.") || !strings.Contains(plan.ExecScript, "docker.m.daocloud.io") {
			t.Fatalf("docker script missing daemon.json backup or mirror entry: %s", plan.ExecScript)
		}
	}

	for _, badMirror := range []string{
		"https://a.com\";rm -rf /",
		"ftp://example.com",
		"https://a..b.com",
		"http://bad mirror.com",
		"https://ok.com/$(id)",
	} {
		if _, err := ValidateAndBuildInstallPlan(22, InstallRequest{
			AppID:      "docker",
			DeployMode: "host",
			Params: map[string]string{
				"mirrorSource":    "aliyun",
				"registryMirrors": badMirror,
			},
		}); err == nil {
			t.Fatalf("expected malicious registry mirror %q rejected", badMirror)
		}
	}
}

func TestValidateAndBuildInstallPlanRejectsDangerousInputs(t *testing.T) {
	cases := []struct {
		name    string
		sshPort int
		req     InstallRequest
	}{
		{
			name:    "invalid app",
			sshPort: 22,
			req:     InstallRequest{AppID: "evilapp"},
		},
		{
			name:    "container name injection",
			sshPort: 22,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", ContainerName: "jk;rm -rf /"},
		},
		{
			name:    "image injection",
			sshPort: 22,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", Image: "jenkins/jenkins:lts$(id)"},
		},
		{
			name:    "forbidden root data dir",
			sshPort: 22,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", DataDir: "/etc"},
		},
		{
			name:    "traversal data dir",
			sshPort: 22,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", DataDir: "/opt/../../etc"},
		},
		{
			name:    "ssh port conflict",
			sshPort: 22022,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", Port: 22022},
		},
		{
			name:    "same primary and secondary port",
			sshPort: 22,
			req:     InstallRequest{AppID: "jenkins", DeployMode: "docker", Port: 8080, SecondaryPort: 8080},
		},
		{
			name:    "invalid docker select option",
			sshPort: 22,
			req:     InstallRequest{AppID: "docker", DeployMode: "host", Params: map[string]string{"mirrorSource": "evil"}},
		},
		{
			name:    "invalid elasticsearch heapSize select",
			sshPort: 22,
			req:     InstallRequest{AppID: "elasticsearch", DeployMode: "docker", Params: map[string]string{"heapSize": "99g"}},
		},
		{
			name:    "invalid memcached maxMemoryMB",
			sshPort: 22,
			req:     InstallRequest{AppID: "memcached", DeployMode: "docker", Params: map[string]string{"maxMemoryMB": "8"}},
		},
		{
			name:    "kafka advertisedHost injection",
			sshPort: 22,
			req:     InstallRequest{AppID: "kafka", DeployMode: "docker", Params: map[string]string{"advertisedHost": "1.1.1.1;id"}},
		},
	}

	for _, tc := range cases {
		if _, err := ValidateAndBuildInstallPlan(tc.sshPort, tc.req); err == nil {
			t.Fatalf("case %q should have been rejected", tc.name)
		}
	}
}

func TestParseHostEnvOutput(t *testing.T) {
	running := parseHostEnvOutput(`===OS===
PRETTY_NAME="Ubuntu 24.04 LTS"
===PKG===
apt-get
===DOCKER===
running
===DOCKER_VER===
Docker version 27.3.1, build ce12230
===COMPOSE_VER===
2.29.7
===END===`)
	if !running.DockerInstalled || !running.DockerRunning || running.DockerVersion != "27.3.1" || running.ComposeVersion != "2.29.7" || running.PkgManager != "apt-get" {
		t.Fatalf("unexpected running env: %+v", running)
	}

	stopped := parseHostEnvOutput("===DOCKER===\nstopped\n===END===")
	if !stopped.DockerInstalled || stopped.DockerRunning {
		t.Fatalf("unexpected stopped env: %+v", stopped)
	}

	missing := parseHostEnvOutput("===DOCKER===\nmissing\n===END===")
	if missing.DockerInstalled || missing.DockerRunning {
		t.Fatalf("unexpected missing env: %+v", missing)
	}
}

func TestParsePreflightOutputConflictsAndWarnings(t *testing.T) {
	plan, err := ValidateAndBuildInstallPlan(22, InstallRequest{
		AppID:         "jenkins",
		DeployMode:    "docker",
		ContainerName: "jenkins",
		Port:          8080,
		SecondaryPort: 50000,
		DataDir:       "/opt/monitor-apps/jenkins_home",
	})
	if err != nil {
		t.Fatalf("ValidateAndBuildInstallPlan: %v", err)
	}

	raw := `===OS===
PRETTY_NAME="CentOS Linux 7 (Core)"
ID="centos"
VERSION_ID="7"
===PKG===
yum
===USER===
0
===DOCKER===
missing
===CONTAINER===
===PORTS===
LISTEN 0 128 0.0.0.0:8080 0.0.0.0:*
===DISK===
/dev/sda1 50000 49000 1000 98% /
===MEM===
4096 512 200
===END===`

	res := parsePreflightOutput(raw, plan)
	if res.CanProceed {
		t.Fatalf("expected CanProceed=false when docker missing and port 8080 occupied")
	}
	checkMap := make(map[string]PreflightCheck)
	for _, c := range res.Checks {
		checkMap[c.Key] = c
	}
	if checkMap["docker"].Status != "error" || checkMap["port_primary"].Status != "error" {
		t.Fatalf("expected docker and port_primary errors, got %+v", checkMap)
	}
	if checkMap["disk"].Status != "warn" || checkMap["memory"].Status != "warn" {
		t.Fatalf("expected disk and memory warnings, got %+v", checkMap)
	}
}

func TestParsePreflightOutputDockerEngineNoPortAndNonRootWarn(t *testing.T) {
	plan, err := ValidateAndBuildInstallPlan(22, InstallRequest{
		AppID:      "docker",
		DeployMode: "host",
		Params:     map[string]string{"mirrorSource": "aliyun"},
	})
	if err != nil {
		t.Fatalf("plan error: %v", err)
	}

	missingRes := parsePreflightOutput(`===OS===
PRETTY_NAME="Ubuntu 22.04 LTS"
ID="ubuntu"
VERSION_ID="22.04"
===PKG===
apt-get
===USER===
1000
===DOCKER===
missing
===PORTS===
LISTEN 0 128 0.0.0.0:80 0.0.0.0:*
===DISK===
/dev/sda1 50000 10000 40000 20% /
===MEM===
4096 2048 1024
===END===`, plan)
	if !missingRes.CanProceed {
		t.Fatalf("expected docker fresh install CanProceed=true, got %+v", missingRes)
	}
	cmap := make(map[string]PreflightCheck)
	for _, c := range missingRes.Checks {
		cmap[c.Key] = c
	}
	if _, hasPort := cmap["port_primary"]; hasPort {
		t.Fatalf("docker preflight should skip port_primary check")
	}
	if cmap["docker_state"].Status != "pass" {
		t.Fatalf("expected docker_state pass when missing, got %+v", cmap["docker_state"])
	}
	if cmap["user_priv"].Status != "warn" {
		t.Fatalf("expected user_priv warn when uid=1000, got %+v", cmap["user_priv"])
	}

	runningRes := parsePreflightOutput("===PKG===\napt-get\n===USER===\n0\n===DOCKER===\nrunning\n===DISK===\n/dev/sda1 50000 10000 40000 20% /\n===MEM===\n4096 2048 1024\n===END===", plan)
	if !runningRes.CanProceed {
		t.Fatalf("expected docker running repair/reconfig CanProceed=true")
	}
	foundWarn := false
	for _, c := range runningRes.Checks {
		if c.Key == "docker_state" && c.Status == "warn" {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected docker_state warn when already running, got %+v", runningRes.Checks)
	}
}

func TestStartInstallDoubleConfirmGate(t *testing.T) {
	mgr := NewManager(nil, nil, nil)
	cfg := config.ServerConfig{ID: "srv-1", Name: "test", Host: "127.0.0.1", Port: 22}
	req := InstallRequest{
		AppID:         "jenkins",
		DeployMode:    "docker",
		ContainerName: "jenkins",
		Image:         "jenkins/jenkins:lts-jdk17",
		Port:          8080,
		SecondaryPort: 50000,
		DataDir:       "/opt/monitor-apps/jenkins_home",
	}
	plan, err := ValidateAndBuildInstallPlan(22, req)
	if err != nil {
		t.Fatalf("plan error: %v", err)
	}

	seedTicket := func(tok string, p *InstallPlan) {
		mgr.mu.Lock()
		mgr.tickets[tok] = confirmTicket{
			Token:          tok,
			ServerID:       cfg.ID,
			AppID:          p.Template.ID,
			PlanHash:       p.PlanHash,
			ExpectedPhrase: p.ExpectedPhrase,
			ExpiresAt:      time.Now().Add(5 * time.Minute),
		}
		mgr.mu.Unlock()
	}

	// 1. 未勾选 DoubleConfirmed 拒绝
	seedTicket("tok-1", plan)
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  req,
		ConfirmToken:    "tok-1",
		ConfirmPhrase:   "INSTALL jenkins",
		DoubleConfirmed: false,
	}); err == nil {
		t.Fatalf("expected rejection when doubleConfirmed=false")
	}

	// 2. 口令错误拒绝
	seedTicket("tok-2", plan)
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  req,
		ConfirmToken:    "tok-2",
		ConfirmPhrase:   "wrong phrase",
		DoubleConfirmed: true,
	}); err == nil {
		t.Fatalf("expected rejection for wrong phrase")
	}

	// 3. 参数被篡改（端口由 8080 改为 9090）拒绝
	seedTicket("tok-3", plan)
	tampered := req
	tampered.Port = 9090
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  tampered,
		ConfirmToken:    "tok-3",
		ConfirmPhrase:   "INSTALL jenkins",
		DoubleConfirmed: true,
	}); err == nil {
		t.Fatalf("expected rejection when parameters tampered after preflight")
	}

	// 4. 令牌重放（已消费）拒绝
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  req,
		ConfirmToken:    "tok-nonexistent",
		ConfirmPhrase:   "INSTALL jenkins",
		DoubleConfirmed: true,
	}); err == nil {
		t.Fatalf("expected rejection for unknown/replayed token")
	}

	// 5. Docker 引擎安装同样强制双重确认
	dockerReq := InstallRequest{
		AppID:      "docker",
		DeployMode: "host",
		Params:     map[string]string{"mirrorSource": "aliyun"},
	}
	dockerPlan, err := ValidateAndBuildInstallPlan(22, dockerReq)
	if err != nil {
		t.Fatalf("docker plan error: %v", err)
	}
	seedTicket("tok-docker", dockerPlan)
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  dockerReq,
		ConfirmToken:    "tok-docker",
		ConfirmPhrase:   "INSTALL docker",
		DoubleConfirmed: false,
	}); err == nil {
		t.Fatalf("expected docker install rejected when doubleConfirmed=false")
	}
}
