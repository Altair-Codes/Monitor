package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/updater"
)

func TestResolveWebContentType(t *testing.T) {
	cases := []struct {
		ext  string
		want string
	}{
		{".js", "application/javascript; charset=utf-8"},
		{".mjs", "application/javascript; charset=utf-8"},
		{".css", "text/css; charset=utf-8"},
		{".svg", "image/svg+xml"},
		{".woff2", "font/woff2"},
		{".json", "application/json; charset=utf-8"},
	}
	for _, tc := range cases {
		got := resolveWebContentType(tc.ext, []byte("console.log(1)"))
		if got != tc.want {
			t.Errorf("resolveWebContentType(%q) = %q; want %q", tc.ext, got, tc.want)
		}
	}
}

func TestMountSPAOverrideAssetContentType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dataDir := t.TempDir()
	assetsDir := filepath.Join(dataDir, "web-dist", "assets")
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "web-dist", "index.html"), []byte("<html><body>ok</body></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte("export const ok = true;"), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := updater.NewManager(dataDir, "", "", nil)
	r := gin.New()
	mountSPA(r, mgr)

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/javascript") {
		t.Fatalf("expected application/javascript Content-Type, got %q", ct)
	}
}
