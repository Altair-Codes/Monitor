package docker

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMatchContainerPathToHostMount(t *testing.T) {
	mounts := []ContainerMountDetail{
		{Type: "bind", Source: "/data/app", Destination: "/app", RW: true},
		{Type: "bind", Source: "/data/logs/roc-business-customer-service", Destination: "/app/logs", RW: true},
		{Type: "bind", Source: "/data/logs/single.log", Destination: "/var/log/single.log", RW: true},
	}

	// 最长前缀优先匹配 /app/logs 而非 /app
	hostPath, m := matchContainerPathToHostMount("/app/logs/2026/info.log", mounts)
	if m == nil || hostPath != "/data/logs/roc-business-customer-service/2026/info.log" {
		t.Fatalf("unexpected match for /app/logs: hostPath=%q mount=%+v", hostPath, m)
	}

	// 单文件精确挂载匹配
	hostPath, m = matchContainerPathToHostMount("/var/log/single.log", mounts)
	if m == nil || hostPath != "/data/logs/single.log" {
		t.Fatalf("unexpected exact file mount match: hostPath=%q mount=%+v", hostPath, m)
	}

	// 未挂载目录返回 nil
	hostPath, m = matchContainerPathToHostMount("/logs/unmounted/spring.log", mounts)
	if m != nil || hostPath != "" {
		t.Fatalf("expected nil match for unmounted path, got hostPath=%q mount=%+v", hostPath, m)
	}
}

func TestAssembleContainerHostLogsReport_DiagnosisAndMapping(t *testing.T) {
	now := time.Now().Unix()
	oldTime := time.Now().Add(-72 * time.Hour).Unix()

	detail := &ContainerInspectDetail{
		ID:      "abcdef1234567890",
		Name:    "roc-customer",
		Image:   "registry.local/roc-customer:v1.0.0",
		LogPath: "/var/lib/docker/containers/abcdef/abcdef-json.log",
		State:   ContainerInspectState{Running: true, PID: 2048},
		Config:  ContainerInspectConfig{WorkingDir: "/app"},
		HostConfig: ContainerInspectHostConfig{
			LogDriver: "json-file",
		},
	}
	mounts := []ContainerMountDetail{
		{Type: "bind", Source: "/data/logs/roc-business-customer-service", Destination: "/app/logs", RW: true},
	}

	t.Run("active process matches host mount", func(t *testing.T) {
		probeOut := fmt.Sprintf(
			"DOCKER_LOG|%d|20480|/var/lib/docker/containers/abcdef/abcdef-json.log\n"+
				"PROC_FD|/app/logs/info.log\n"+
				"PROC_FD|/usr/lib/jvm/rt.jar\n"+
				"PROC_FD|/dev/pts/0\n"+
				"MOUNT_FILE|%d|409600|/data/logs/roc-business-customer-service/info.log\n",
			now, now,
		)
		rep := assembleContainerHostLogsReport(detail, mounts, probeOut)
		if rep.Diagnosis.Level != "healthy" {
			t.Fatalf("expected healthy diagnosis, got %+v", rep.Diagnosis)
		}
		if len(rep.Files) != 2 {
			t.Fatalf("expected 2 files, got %d: %+v", len(rep.Files), rep.Files)
		}
		if !rep.Files[0].OpenedByProcess || rep.Files[0].SourceType != LogSourceHostMount {
			t.Fatalf("expected active host_mount file first, got %+v", rep.Files[0])
		}
		if rep.Files[0].ContainerPath != "/app/logs/info.log" {
			t.Fatalf("expected containerPath mapped, got %q", rep.Files[0].ContainerPath)
		}
	})

	t.Run("process writes unmounted container internal file while host mount stale", func(t *testing.T) {
		probeOut := fmt.Sprintf(
			"DOCKER_LOG|%d|1024|/var/lib/docker/containers/abcdef/abcdef-json.log\n"+
				"PROC_FD|/logs/spring.log\n"+
				"MOUNT_FILE|%d|512|/data/logs/roc-business-customer-service/old-2024.log\n",
			now, oldTime,
		)
		rep := assembleContainerHostLogsReport(detail, mounts, probeOut)
		if rep.Diagnosis.Level != "warn" {
			t.Fatalf("expected warn diagnosis when writing unmounted path, got %+v", rep.Diagnosis)
		}
		if len(rep.Diagnosis.UnmountedLogPaths) != 1 || rep.Diagnosis.UnmountedLogPaths[0] != "/logs/spring.log" {
			t.Fatalf("expected unmounted log path recorded, got %+v", rep.Diagnosis.UnmountedLogPaths)
		}
		if !strings.Contains(rep.Diagnosis.Detail, "/logs/spring.log") {
			t.Fatalf("expected detail to mention unmounted path, got %q", rep.Diagnosis.Detail)
		}
		if rep.Files[0].SourceType != LogSourceContainerInternal || !rep.Files[0].OpenedByProcess {
			t.Fatalf("expected unmounted active file prioritized, got %+v", rep.Files[0])
		}
	})
}

func TestValidateDockerSinceAndBuildCmd(t *testing.T) {
	if got, err := ValidateDockerSince("7d"); err != nil || got != "168h" {
		t.Fatalf("expected 7d -> 168h, got %q err=%v", got, err)
	}
	if got, err := ValidateDockerSince("today"); err != nil || got != "today" {
		t.Fatalf("expected today, got %q err=%v", got, err)
	}
	if _, err := ValidateDockerSince("1h; rm -rf /"); err == nil {
		t.Fatal("expected injection since rejected")
	}

	cmd, err := BuildDockerLogsDownloadCommand("roc-customer", 5000, "1h")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(cmd, "--tail 5000") || !strings.Contains(cmd, "--since '1h'") || !strings.Contains(cmd, "'roc-customer'") {
		t.Fatalf("unexpected command: %s", cmd)
	}
}

func TestValidateCleanAbsPath(t *testing.T) {
	for _, bad := range []string{"", "relative/a.log", "/data/../etc/passwd", "/data/a\x00.log"} {
		if _, err := validateCleanAbsPath(bad); err == nil {
			t.Fatalf("expected %q rejected", bad)
		}
	}
	got, err := validateCleanAbsPath("/data/logs/app//info.log")
	if err != nil || got != "/data/logs/app/info.log" {
		t.Fatalf("unexpected clean path: %q err=%v", got, err)
	}
}

func TestResolveMountScanTargets_SharedParentNarrowing(t *testing.T) {
	mounts := []ContainerMountDetail{
		{Type: "bind", Source: "/data/logs", Destination: "/logs", RW: true},
	}
	procLogs := []string{"/logs/roc-business-customer-service/2026-12-07.log"}
	targets, activeHost, unmounted := resolveMountScanTargets("roc-customer", mounts, procLogs)
	if len(unmounted) != 0 {
		t.Fatalf("expected no unmounted logs, got %+v", unmounted)
	}
	if len(activeHost) != 1 || activeHost[0] != "/data/logs/roc-business-customer-service/2026-12-07.log" {
		t.Fatalf("unexpected activeHost: %+v", activeHost)
	}
	if len(targets) != 1 || targets[0].Path != "/data/logs/roc-business-customer-service" {
		t.Fatalf("expected scan target narrowed to service subdir, got %+v", targets)
	}
}

func TestAssembleReport_SharedMountUnmatchedWarning(t *testing.T) {
	now := time.Now().Unix()
	detail := &ContainerInspectDetail{
		ID:      "a2411b6d718c",
		Name:    "roc-component-usermanager",
		Image:   "repo/roc-component-usermanager:v1",
		LogPath: "/data/docker/containers/a2411b6d718c/a2411b6d718c-json.log",
		State:   ContainerInspectState{Running: true, PID: 21241},
		HostConfig: ContainerInspectHostConfig{
			LogDriver: "json-file",
		},
	}
	mounts := []ContainerMountDetail{
		{Type: "bind", Source: "/data/logs", Destination: "/logs", RW: true},
	}
	probeOut := fmt.Sprintf(
		"DOCKER_LOG|%d|524288|/data/docker/containers/a2411b6d718c/a2411b6d718c-json.log\n"+
			"SHARED_MOUNT_NO_MATCH|/data/logs\n",
		now,
	)
	rep := assembleContainerHostLogsReport(detail, mounts, probeOut)
	if rep.Diagnosis.Level != "warn" || !strings.Contains(rep.Diagnosis.Title, "共享挂载目录") {
		t.Fatalf("expected shared mount warn diagnosis, got %+v", rep.Diagnosis)
	}
	if len(rep.Mounts) != 1 || !rep.Mounts[0].SharedParentUnmatched {
		t.Fatalf("expected SharedParentUnmatched=true, got %+v", rep.Mounts)
	}
	if len(rep.Files) != 1 || rep.Files[0].SourceType != LogSourceDockerJSON {
		t.Fatalf("expected only docker_json file, got %+v", rep.Files)
	}
}

func TestSplitCompleteUTF8AndStreamPipe(t *testing.T) {
	// 构造恰好在多字节中文 UTF-8 字符中间断开的两次读取流
	msg := "2026-12-07 INFO 登录信息检查: 成功处理中文日志记录\n"
	raw := []byte(msg)
	cutIdx := strings.Index(msg, "登") + 1 // 故意切在 3 字节汉字「登」的第 1 个字节后
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(raw[:cutIdx])
		_, _ = pw.Write(raw[cutIdx:])
		_ = pw.Close()
	}()

	var frames [][]byte
	if err := streamPipeUTF8ToWS(pr, func(chunk []byte) error {
		cp := append([]byte(nil), chunk...)
		if !utf8.Valid(cp) {
			t.Fatalf("emitted non-UTF-8 WebSocket frame: %x", cp)
		}
		frames = append(frames, cp)
		return nil
	}); err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}

	var joined strings.Builder
	for _, f := range frames {
		joined.Write(f)
	}
	if joined.String() != msg {
		t.Fatalf("reconstructed text mismatch: got %q want %q", joined.String(), msg)
	}
}



