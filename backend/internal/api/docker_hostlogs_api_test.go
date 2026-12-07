package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"monitor-server/internal/config"
)

func TestDockerHostLogsRoutesGuardAndValidation(t *testing.T) {
	dataDir := t.TempDir()
	cfgPath := filepath.Join(dataDir, "servers.json")
	cfgMgr, err := config.NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Upsert(config.ServerConfig{
		ID:   "srv-1",
		Name: "prod-test",
		Host: "127.0.0.1",
		Port: 22,
		User: "root",
	}); err != nil {
		t.Fatal(err)
	}

	serverApp := NewServerApp("server", cfgMgr, nil, dataDir)
	serverRouter := SetupRouter(serverApp)

	standaloneApp := NewServerApp("standalone", cfgMgr, nil, dataDir)
	standaloneRouter := SetupRouter(standaloneApp)

	// 1. server 模式下禁止调用 download-local 落盘
	body, _ := json.Marshal(map[string]any{
		"sourceType": "host_mount",
		"path":       "/data/logs/app.log",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/servers/srv-1/docker/containers/c1/host-logs/download-local", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:54321"
	w := httptest.NewRecorder()
	serverRouter.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for host-logs/download-local in server mode, got %d (%s)", w.Code, w.Body.String())
	}

	// 2. standalone 模式非环回地址同样拒绝落盘
	nonLoopReq := httptest.NewRequest(http.MethodPost, "/api/servers/srv-1/docker/containers/c1/logs/download-local", bytes.NewReader([]byte(`{}`)))
	nonLoopReq.Header.Set("Content-Type", "application/json")
	nonLoopReq.RemoteAddr = "203.0.113.8:54321"
	nonLoopW := httptest.NewRecorder()
	standaloneRouter.ServeHTTP(nonLoopW, nonLoopReq)
	if nonLoopW.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback logs/download-local, got %d (%s)", nonLoopW.Code, nonLoopW.Body.String())
	}

	// 3. 缺少 path 参数时拦截 400
	emptyPathReq := httptest.NewRequest(http.MethodGet, "/api/servers/srv-1/docker/containers/c1/host-logs/download?sourceType=host_mount", nil)
	emptyPathW := httptest.NewRecorder()
	standaloneRouter.ServeHTTP(emptyPathW, emptyPathReq)
	if emptyPathW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when path is missing, got %d (%s)", emptyPathW.Code, emptyPathW.Body.String())
	}

	emptyLocalReq := httptest.NewRequest(http.MethodPost, "/api/servers/srv-1/docker/containers/c1/host-logs/download-local", bytes.NewReader([]byte(`{"sourceType":"host_mount"}`)))
	emptyLocalReq.Header.Set("Content-Type", "application/json")
	emptyLocalReq.RemoteAddr = "127.0.0.1:54321"
	emptyLocalW := httptest.NewRecorder()
	standaloneRouter.ServeHTTP(emptyLocalW, emptyLocalReq)
	if emptyLocalW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when local download path is missing, got %d (%s)", emptyLocalW.Code, emptyLocalW.Body.String())
	}

	// 4. 非法 since 注入参数在开始流式传输前即被 400 拦截
	badSinceReq := httptest.NewRequest(http.MethodGet, "/api/servers/srv-1/docker/containers/c1/logs/download?since=1h;id", nil)
	badSinceW := httptest.NewRecorder()
	standaloneRouter.ServeHTTP(badSinceW, badSinceReq)
	if badSinceW.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid since parameter, got %d (%s)", badSinceW.Code, badSinceW.Body.String())
	}
}
