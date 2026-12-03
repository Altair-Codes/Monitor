package docker

import (
	"strings"
	"testing"
)

func TestParseInspectContainerDetail(t *testing.T) {
	raw := `[
  {
    "Id": "0123456789abcdef0123456789abcdef",
    "Name": "/roc-api",
    "Image": "sha256:abc123",
    "Created": "2026-12-01T10:00:00Z",
    "Platform": "linux",
    "Driver": "overlay2",
    "RestartCount": 2,
    "State": {
      "Status": "running",
      "Running": true,
      "Paused": false,
      "Restarting": false,
      "OOMKilled": false,
      "Pid": 1432,
      "ExitCode": 0,
      "StartedAt": "2026-12-01T10:01:00Z",
      "FinishedAt": "0001-01-01T00:00:00Z"
    },
    "Config": {
      "Hostname": "roc-api-host",
      "User": "1000",
      "WorkingDir": "/app",
      "Entrypoint": ["/docker-entrypoint.sh"],
      "Cmd": ["node", "server.js"],
      "Env": ["APP_ENV=prod", "DB_PASSWORD=supersecret", "JWT_TOKEN=tok123"],
      "Image": "repo/app:v2.0",
      "Labels": {"com.docker.compose.project": "roc"}
    },
    "HostConfig": {
      "NetworkMode": "roc_net",
      "Privileged": false,
      "Memory": 1073741824,
      "NanoCpus": 2000000000,
      "RestartPolicy": {"Name": "on-failure", "MaximumRetryCount": 5},
      "LogConfig": {"Type": "json-file"}
    },
    "Mounts": [
      {"Type": "volume", "Name": "pg_data", "Source": "/var/lib/docker/volumes/pg_data/_data", "Destination": "/data", "Mode": "rw", "RW": true}
    ],
    "NetworkSettings": {
      "Ports": {
        "8080/tcp": [{"HostIp": "0.0.0.0", "HostPort": "18080"}]
      },
      "Networks": {
        "roc_net": {"IPAddress": "172.20.0.5", "Gateway": "172.20.0.1", "MacAddress": "02:42:ac:14:00:05", "Aliases": ["api"]}
      }
    }
  }
]`
	detail, err := parseInspectContainerDetail(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.Name != "roc-api" || detail.ShortID != "0123456789ab" {
		t.Fatalf("unexpected id/name: %+v", detail)
	}
	if detail.HostConfig.RestartPolicy != "on-failure:5" {
		t.Fatalf("expected on-failure:5, got %s", detail.HostConfig.RestartPolicy)
	}
	if len(detail.Config.Env) != 3 {
		t.Fatalf("expected 3 env entries, got %d", len(detail.Config.Env))
	}
	if detail.Config.Env[0].Sensitive || detail.Config.Env[0].MaskedValue != "prod" {
		t.Fatalf("unexpected non-sensitive env: %+v", detail.Config.Env[0])
	}
	if !detail.Config.Env[1].Sensitive || detail.Config.Env[1].MaskedValue != "******" || detail.Config.Env[1].Value != "supersecret" {
		t.Fatalf("unexpected sensitive env masking: %+v", detail.Config.Env[1])
	}
	if len(detail.Ports) != 1 || detail.Ports[0].HostPort != "18080" {
		t.Fatalf("unexpected ports: %+v", detail.Ports)
	}
	if len(detail.Mounts) != 1 || detail.Mounts[0].Name != "pg_data" || !detail.Mounts[0].RW {
		t.Fatalf("unexpected mounts: %+v", detail.Mounts)
	}
	if len(detail.Networks) != 1 || detail.Networks[0].IPAddress != "172.20.0.5" {
		t.Fatalf("unexpected networks: %+v", detail.Networks)
	}
}

func TestBuildCreateContainerCommand(t *testing.T) {
	req := CreateContainerRequest{
		Name:          "web-demo",
		Image:         "nginx:1.25-alpine",
		Ports:         []string{"8080:80"},
		Volumes:       []string{"/opt/html:/usr/share/nginx/html:ro"},
		Envs:          []string{"API_TOKEN=secret_val", "APP_PORT=80"},
		Network:       "app-net",
		RestartPolicy: "unless-stopped",
		WorkingDir:    "/usr/share/nginx",
		Cmd:           "nginx -g daemon\\ off;",
	}
	runCmd, previewCmd, err := buildCreateContainerCommand(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(runCmd, "docker run -d --name 'web-demo' --restart 'unless-stopped' --network 'app-net' -w '/usr/share/nginx' -p '8080:80'") {
		t.Fatalf("unexpected runCmd: %s", runCmd)
	}
	if !strings.Contains(runCmd, "API_TOKEN=secret_val") {
		t.Fatalf("runCmd missing raw secret env: %s", runCmd)
	}
	if strings.Contains(previewCmd, "secret_val") || !strings.Contains(previewCmd, "API_TOKEN=***") {
		t.Fatalf("previewCmd failed to mask secret: %s", previewCmd)
	}

	if _, _, err := buildCreateContainerCommand(CreateContainerRequest{Image: "alpine", RestartPolicy: "evil;rm"}); err == nil {
		t.Fatal("expected error for invalid restart policy")
	}
}

func TestParseComposeStacksOutput(t *testing.T) {
	out := `111111111111abcd|/app-web-1|running|nginx:latest|app-stack|web|/opt/app|/opt/app/docker-compose.yml
222222222222efgh|/app-db-1|exited|postgres:15|app-stack|db|/opt/app|/opt/app/docker-compose.yml
333333333333ijkl|/standalone|running|redis:7|<no value>|<no value>|<no value>|<no value>
444444444444mnop|/cache-redis-1|running|redis:7|cache|redis|/opt/cache|/opt/cache/compose.yaml`

	stacks := parseComposeStacksOutput(out)
	if len(stacks) != 2 {
		t.Fatalf("expected 2 compose stacks, got %d: %+v", len(stacks), stacks)
	}
	if stacks[0].Project != "app-stack" || stacks[0].Status != "partial" || stacks[0].RunningServices != 1 || stacks[0].StoppedServices != 1 {
		t.Fatalf("unexpected stack[0]: %+v", stacks[0])
	}
	if stacks[1].Project != "cache" || stacks[1].Status != "running" || stacks[1].TotalServices != 1 {
		t.Fatalf("unexpected stack[1]: %+v", stacks[1])
	}
}

func TestParseVolumesOutput(t *testing.T) {
	out := `===VOLUMES===
pg_data|local|/var/lib/docker/volumes/pg_data/_data|local
unused_vol|local|/var/lib/docker/volumes/unused_vol/_data|local
===MOUNTS===
/db-1|pg_data,
/api-1|`

	vols := parseVolumesOutput(out)
	if len(vols) != 2 {
		t.Fatalf("expected 2 volumes, got %d", len(vols))
	}
	if vols[0].Name != "pg_data" || !vols[0].InUse || len(vols[0].UsedBy) != 1 || vols[0].UsedBy[0] != "db-1" {
		t.Fatalf("expected pg_data in use by db-1, got %+v", vols[0])
	}
	if vols[1].Name != "unused_vol" || vols[1].InUse {
		t.Fatalf("expected unused_vol not in use, got %+v", vols[1])
	}
}

func TestParseNetworksJSON(t *testing.T) {
	raw := `[
  {
    "Id": "aaaa111122223333",
    "Name": "custom-net",
    "Driver": "bridge",
    "Scope": "local",
    "Internal": true,
    "IPAM": {"Config": [{"Subnet": "172.25.0.0/16", "Gateway": "172.25.0.1"}]},
    "Containers": {
      "c1": {"Name": "api-svc"},
      "c2": {"Name": "db-svc"}
    }
  },
  {
    "Id": "bbbb444455556666",
    "Name": "bridge",
    "Driver": "bridge",
    "Scope": "local",
    "Internal": false,
    "IPAM": {"Config": [{"Subnet": "172.17.0.0/16", "Gateway": "172.17.0.1"}]},
    "Containers": {}
  }
]`
	nets, err := parseNetworksJSON(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(nets) != 2 {
		t.Fatalf("expected 2 networks, got %d", len(nets))
	}
	if !nets[0].IsSystem || nets[0].Name != "bridge" {
		t.Fatalf("expected system bridge network sorted first, got %+v", nets[0])
	}
	if nets[1].IsSystem || nets[1].ContainerCount != 2 || nets[1].Subnet != "172.25.0.0/16" || !nets[1].Internal {
		t.Fatalf("unexpected custom network: %+v", nets[1])
	}
}

func TestBuildExecCommand(t *testing.T) {
	if got := buildExecCommand("my'cid", "bash"); got != "docker exec -it 'my'\"'\"'cid' bash" {
		t.Fatalf("unexpected bash exec cmd: %s", got)
	}
	if got := buildExecCommand("abc", "sh"); got != "docker exec -it 'abc' sh" {
		t.Fatalf("unexpected sh exec cmd: %s", got)
	}
	if got := buildExecCommand("abc", "auto"); !strings.Contains(got, "command -v bash") {
		t.Fatalf("expected auto shell detection, got: %s", got)
	}
}
