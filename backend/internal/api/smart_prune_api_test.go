package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"monitor-server/internal/config"
)

func TestSmartPruneRoutesValidation(t *testing.T) {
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

	app := NewServerApp("standalone", cfgMgr, nil, dataDir)
	router := SetupRouter(app)

	cases := []struct {
		name   string
		path   string
		body   string
		status int
	}{
		{
			name:   "preview negative retentionDays",
			path:   "/api/servers/srv-1/docker/images/smart-prune-preview",
			body:   `{"retentionDays":-1}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "preview oversized retentionDays",
			path:   "/api/servers/srv-1/docker/images/smart-prune-preview",
			body:   `{"retentionDays":9999}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "preview invalid tzOffsetMinutes",
			path:   "/api/servers/srv-1/docker/images/smart-prune-preview",
			body:   `{"retentionDays":7,"tzOffsetMinutes":2000}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "execute invalid retentionDays",
			path:   "/api/servers/srv-1/docker/images/smart-prune",
			body:   `{"retentionDays":-3}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "preview unknown server",
			path:   "/api/servers/missing-srv/docker/images/smart-prune-preview",
			body:   `{}`,
			status: http.StatusBadRequest,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("%s: got status %d (%s), want %d", tc.name, w.Code, w.Body.String(), tc.status)
			}
		})
	}
}
