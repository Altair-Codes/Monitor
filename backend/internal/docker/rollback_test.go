package docker

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShellQuoteAndMaskSensitiveEnv(t *testing.T) {
	if got := shellQuote("hello 'world'"); got != `'hello '"'"'world'"'"''` {
		t.Fatalf("unexpected shellQuote result: %s", got)
	}
	if got := safeArg("test-box\n$(id)"); got != `'test-box$(id)'` {
		t.Fatalf("expected safeArg to strip newline and single-quote payload, got %s", got)
	}
	if got := maskSensitiveEnv("DB_PASSWORD=supersecret"); got != "DB_PASSWORD=***" {
		t.Fatalf("expected password env masked, got %s", got)
	}
	if got := maskSensitiveEnv("SPRING_PROFILES_ACTIVE=prod"); got != "SPRING_PROFILES_ACTIVE=prod" {
		t.Fatalf("expected normal env kept, got %s", got)
	}
}

func TestBuildRollbackPlanPreservesConfigAndInheritsDefaultCmd(t *testing.T) {
	raw := `[{
		"Id": "abcdef1234567890",
		"Name": "/roc-component-basedata",
		"Image": "sha256:new",
		"State": {"Running": true, "Status": "running"},
		"Config": {
			"Hostname": "abcdef123456",
			"User": "1000:1000",
			"Env": ["PATH=/usr/local/sbin:/usr/local/bin", "SPRING_PROFILES_ACTIVE=test", "NACOS_PASSWORD=secret123"],
			"Image": "registry.example.com/app/backend-service:v2",
			"WorkingDir": "/app",
			"Entrypoint": ["java", "-jar"],
			"Cmd": ["app.jar"],
			"Labels": {"app": "roc", "com.docker.compose.project": "ignored"}
		},
		"HostConfig": {
			"Binds": ["/data/logs:/app/logs", "/etc/localtime:/etc/localtime:ro"],
			"NetworkMode": "roc-net",
			"RestartPolicy": {"Name": "always", "MaximumRetryCount": 0},
			"PortBindings": {
				"8080/tcp": [{"HostIp": "0.0.0.0", "HostPort": "18080"}]
			}
		},
		"NetworkSettings": {
			"Networks": {
				"roc-net": {},
				"extra-bus": {}
			}
		}
	}]`

	var cs []inspectContainer
	if err := json.Unmarshal([]byte(raw), &cs); err != nil {
		t.Fatal(err)
	}

	baseImg := &inspectImage{}
	baseImg.Config.Entrypoint = []string{"java", "-jar"}
	baseImg.Config.Cmd = []string{"app.jar"}

	plan, err := buildRollbackPlan(&cs[0], baseImg, "registry.example.com/app/backend-service:v1")
	if err != nil {
		t.Fatalf("buildRollbackPlan failed: %v", err)
	}

	if plan.ContainerName != "roc-component-basedata" {
		t.Fatalf("unexpected container name: %s", plan.ContainerName)
	}
	if plan.MountCount != 2 || plan.PortCount != 1 || plan.EnvCount != 2 {
		t.Fatalf("unexpected counts: mounts=%d ports=%d env=%d", plan.MountCount, plan.PortCount, plan.EnvCount)
	}
	if !strings.Contains(plan.RunCommand, `--restart 'always'`) {
		t.Fatalf("missing restart policy in command: %s", plan.RunCommand)
	}
	if !strings.Contains(plan.RunCommand, `--network 'roc-net'`) {
		t.Fatalf("missing network mode in command: %s", plan.RunCommand)
	}
	if !strings.Contains(plan.RunCommand, `-p '18080:8080/tcp'`) {
		t.Fatalf("missing port binding in command: %s", plan.RunCommand)
	}
	if !strings.Contains(plan.RunCommand, `-v '/data/logs:/app/logs'`) {
		t.Fatalf("missing volume bind in command: %s", plan.RunCommand)
	}
	if !strings.Contains(plan.RunCommand, `'registry.example.com/app/backend-service:v1'`) {
		t.Fatalf("missing target image in command: %s", plan.RunCommand)
	}
	if strings.Contains(plan.RunCommand, `'app.jar'`) {
		t.Fatalf("expected default cmd inherited, not hardcoded: %s", plan.RunCommand)
	}
	if !strings.Contains(plan.PreviewCommand, `NACOS_PASSWORD=***`) {
		t.Fatalf("expected sensitive env masked in preview: %s", plan.PreviewCommand)
	}
	if strings.Contains(plan.PreviewCommand, `secret123`) {
		t.Fatalf("secret leaked in preview command: %s", plan.PreviewCommand)
	}
	if len(plan.ConnectCommands) != 1 || !strings.Contains(plan.ConnectCommands[0], `'extra-bus'`) {
		t.Fatalf("expected extra network connect command, got %+v", plan.ConnectCommands)
	}
}
