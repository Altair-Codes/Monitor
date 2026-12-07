package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"monitor-server/internal/config"
)

func TestRuntimeStatsAndLowPowerTrimEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	cfgMgr, err := config.NewConfigManager(filepath.Join(dataDir, "servers.json"))
	if err != nil {
		t.Fatal(err)
	}

	app := NewServerApp("standalone", cfgMgr, nil, dataDir)
	defer app.Pool.CloseAll()
	r := SetupRouter(app)

	req := httptest.NewRequest(http.MethodGet, "/api/system/runtime-stats", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/system/runtime-stats, got %d body=%s", w.Code, w.Body.String())
	}

	var statsResp struct {
		Data struct {
			EventDriven        bool   `json:"eventDriven"`
			BudgetBytes        uint64 `json:"budgetBytes"`
			MemoryLimitBytes   uint64 `json:"memoryLimitBytes"`
			CoreFootprintBytes uint64 `json:"coreFootprintBytes"`
			SSHPool            struct {
				IdleTimeoutSec int `json:"idleTimeoutSec"`
				MaxPerHost     int `json:"maxPerHost"`
			} `json:"sshPool"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &statsResp); err != nil {
		t.Fatalf("failed to decode runtime-stats response: %v", err)
	}
	if !statsResp.Data.EventDriven || statsResp.Data.BudgetBytes != 100<<20 {
		t.Fatalf("unexpected runtime-stats payload: %+v", statsResp.Data)
	}
	if statsResp.Data.CoreFootprintBytes == 0 {
		t.Fatalf("expected non-zero coreFootprintBytes")
	}
	if statsResp.Data.SSHPool.IdleTimeoutSec != 90 || statsResp.Data.SSHPool.MaxPerHost != 3 {
		t.Fatalf("unexpected sshPool policy defaults: %+v", statsResp.Data.SSHPool)
	}

	trimReq := httptest.NewRequest(http.MethodPost, "/api/system/low-power/trim", nil)
	trimW := httptest.NewRecorder()
	r.ServeHTTP(trimW, trimReq)
	if trimW.Code != http.StatusOK {
		t.Fatalf("expected 200 for POST /api/system/low-power/trim, got %d body=%s", trimW.Code, trimW.Body.String())
	}
}
