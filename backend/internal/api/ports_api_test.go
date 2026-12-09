package api

import (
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
}
