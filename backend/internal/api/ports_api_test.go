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

func TestServerPortsEndpointValidation(t *testing.T) {
	dataDir := t.TempDir()
	cfgMgr, err := config.NewConfigManager(filepath.Join(dataDir, "servers.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfgMgr.Upsert(config.ServerConfig{
		ID:       "srv-1",
		Name:     "test-host",
		Host:     "10.0.0.10",
		Port:     22,
		User:     "root",
		AuthType: "password",
		Password: "secret",
	}); err != nil {
		t.Fatal(err)
	}

	app := NewServerApp("standalone", cfgMgr, nil, dataDir)
	defer app.Pool.CloseAll()
	r := SetupRouter(app)

	for _, url := range []string{
		"/api/servers/missing-server/ports",
		"/api/servers/missing-server/ports?force=1",
	} {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d body=%s", url, w.Code, w.Body.String())
		}
		var errBody struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &errBody); err != nil || errBody.Error == "" {
			t.Fatalf("expected non-empty JSON error for %s, got %s", url, w.Body.String())
		}
	}

	// 校验非法防火墙总开关与规则注入参数被 400 拦截
	for _, tc := range []struct {
		url  string
		body string
	}{
		{"/api/servers/srv-1/ports/firewall/toggle", `{"engine":"iptables","enabled":true}`},
		{"/api/servers/srv-1/ports/firewall/rule", `{"operation":"add","portSpec":"80;id","protocol":"tcp","direction":"in","action":"allow"}`},
		{"/api/servers/srv-1/ports/firewall/rule", `{"operation":"remove","portSpec":"22","protocol":"tcp","direction":"in","action":"allow"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.url, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s body=%s, got %d resp=%s", tc.url, tc.body, w.Code, w.Body.String())
		}
	}
}
