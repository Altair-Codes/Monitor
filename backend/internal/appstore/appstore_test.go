package appstore

import (
	"strings"
	"testing"
	"time"

	"monitor-server/internal/config"
)

func TestValidateAndBuildInstallPlanAllTemplatesAndMasking(t *testing.T) {
	catalog := GetCatalog()
	if len(catalog) != 8 {
		t.Fatalf("expected 8 catalog apps, got %d", len(catalog))
	}

	for _, tpl := range catalog {
		params := make(map[string]string)
		for _, f := range tpl.Fields {
			if f.Required {
				if f.Type == "password" {
					params[f.Key] = "SuperSecret#123"
				} else if f.DefaultValue != "" {
					params[f.Key] = f.DefaultValue
				} else {
					params[f.Key] = "admin"
				}
			}
		}
		plan, err := ValidateAndBuildInstallPlan(22, InstallRequest{
			AppID:         tpl.ID,
			DeployMode:    tpl.RecommendedMode,
			ContainerName: tpl.DefaultContainerName,
			Image:         tpl.DefaultImage,
			Port:          tpl.DefaultPort,
			SecondaryPort: tpl.SecondaryPort,
			DataDir:       tpl.DefaultDataDir,
			MemoryLimit:   tpl.DefaultMemoryLimit,
			Params:        params,
		})
		if err != nil {
			t.Fatalf("template %s failed validation: %v", tpl.ID, err)
		}
		if strings.Contains(plan.PreviewScript, "SuperSecret#123") {
			t.Fatalf("template %s leaked secret into previewScript: %s", tpl.ID, plan.PreviewScript)
		}
		if plan.ExpectedPhrase != "INSTALL "+tpl.ID {
			t.Fatalf("unexpected expectedPhrase for %s: %q", tpl.ID, plan.ExpectedPhrase)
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
	}

	for _, tc := range cases {
		if _, err := ValidateAndBuildInstallPlan(tc.sshPort, tc.req); err == nil {
			t.Fatalf("case %q should have been rejected", tc.name)
		}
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

	seedTicket := func(tok string) {
		mgr.mu.Lock()
		mgr.tickets[tok] = confirmTicket{
			Token:          tok,
			ServerID:       cfg.ID,
			AppID:          plan.Template.ID,
			PlanHash:       plan.PlanHash,
			ExpectedPhrase: plan.ExpectedPhrase,
			ExpiresAt:      time.Now().Add(5 * time.Minute),
		}
		mgr.mu.Unlock()
	}

	// 1. 未勾选 DoubleConfirmed 拒绝
	seedTicket("tok-1")
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  req,
		ConfirmToken:    "tok-1",
		ConfirmPhrase:   "INSTALL jenkins",
		DoubleConfirmed: false,
	}); err == nil {
		t.Fatalf("expected rejection when doubleConfirmed=false")
	}

	// 2. 口令错误拒绝
	seedTicket("tok-2")
	if _, err := mgr.StartInstall(cfg, ExecuteInstallRequest{
		InstallRequest:  req,
		ConfirmToken:    "tok-2",
		ConfirmPhrase:   "wrong phrase",
		DoubleConfirmed: true,
	}); err == nil {
		t.Fatalf("expected rejection for wrong phrase")
	}

	// 3. 参数被篡改（端口由 8080 改为 9090）拒绝
	seedTicket("tok-3")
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
}
