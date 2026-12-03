package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"monitor-server/internal/version"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.1", "1.0.0", 1},
		{"v1.2.0", "1.1.9", 1},
		{"2.0.0", "1.9.9", 1},
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.1", -1},
		{"1.2.0-beta.1", "1.1.0", 1},
	}
	for _, c := range cases {
		if got := CompareSemver(c.a, c.b); got != c.want {
			t.Errorf("CompareSemver(%q, %q) = %d; want %d", c.a, c.b, got, c.want)
		}
	}
}

func buildTestTarGz(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for name, content := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestApplyFrontendUpdateAndRollback(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"index.html":        "<html><body>v2.0.0</body></html>",
		"assets/app.js":     "console.log('v2.0.0')",
	})
	sum := sha256.Sum256(archiveBytes)
	archiveSHA := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			m := Manifest{
				Version:         "2.0.0",
				FrontendVersion: "2.0.0",
				ReleaseNotes:    "test release",
				Assets: map[string]AssetInfo{
					"frontend": {
						URL:    srv.URL + "/frontend-dist.tar.gz",
						SHA256: archiveSHA,
						Size:   int64(len(archiveBytes)),
					},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/frontend-dist.tar.gz":
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	mgr := NewManager(dataDir, filepath.Join(dataDir, "monitor-core"), srv.URL+"/manifest.json", nil)

	checkRes, err := mgr.CheckUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckUpdate failed: %v", err)
	}
	if !checkRes.HasFrontendUpdate {
		t.Fatal("expected HasFrontendUpdate to be true")
	}

	applyRes, err := mgr.ApplyFrontendUpdate(context.Background())
	if err != nil {
		t.Fatalf("ApplyFrontendUpdate failed: %v", err)
	}
	if applyRes.RestartRequired {
		t.Fatal("expected frontend update not to require restart")
	}
	if !mgr.HasWebDistOverride() {
		t.Fatal("expected HasWebDistOverride to be true after update")
	}
	if got := mgr.CurrentFrontendVersion(); got != "2.0.0" {
		t.Fatalf("CurrentFrontendVersion = %q; want 2.0.0", got)
	}

	if err := mgr.RollbackFrontend(); err != nil {
		t.Fatalf("RollbackFrontend failed: %v", err)
	}
	if mgr.HasWebDistOverride() {
		t.Fatal("expected HasWebDistOverride to be false after rollback")
	}
	if got := mgr.CurrentFrontendVersion(); got != version.Version {
		t.Fatalf("CurrentFrontendVersion after rollback = %q; want %q", got, version.Version)
	}
}

func TestApplyFrontendRejectsBadChecksumAndZipSlip(t *testing.T) {
	badArchive := buildTestTarGz(t, map[string]string{
		"../evil.txt": "pwn",
		"index.html":  "<html></html>",
	})
	sum := sha256.Sum256(badArchive)
	validSHAOfBadArchive := hex.EncodeToString(sum[:])

	var currentSHA string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			m := Manifest{
				Version:         "2.0.0",
				FrontendVersion: "2.0.0",
				Assets: map[string]AssetInfo{
					"frontend": {
						URL:    srv.URL + "/frontend-dist.tar.gz",
						SHA256: currentSHA,
					},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/frontend-dist.tar.gz":
			_, _ = w.Write(badArchive)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	mgr := NewManager(dataDir, "", srv.URL+"/manifest.json", nil)

	// 1. 错误 SHA256 必须拦截
	currentSHA = strings.Repeat("0", 64)
	if _, err := mgr.ApplyFrontendUpdate(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("expected SHA256 mismatch error, got: %v", err)
	}

	// 2. 路径穿越必须拦截
	currentSHA = validSHAOfBadArchive
	if _, err := mgr.ApplyFrontendUpdate(context.Background()); err == nil || !strings.Contains(err.Error(), "路径穿越") {
		t.Fatalf("expected zip-slip error, got: %v", err)
	}
}

func TestApplyCoreUpdateWritesNewBinaryAndTriggersRestart(t *testing.T) {
	coreBytes := []byte("fake-new-core-binary")
	sum := sha256.Sum256(coreBytes)
	coreSHA := hex.EncodeToString(sum[:])
	platform := version.PlatformKey()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			m := Manifest{
				Version: "9.9.9",
				Assets: map[string]AssetInfo{
					platform: {
						URL:    srv.URL + "/monitor-core",
						SHA256: coreSHA,
						Size:   int64(len(coreBytes)),
					},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/monitor-core":
			_, _ = w.Write(coreBytes)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	execPath := filepath.Join(dataDir, "monitor-core")
	var restarted atomic.Bool
	mgr := NewManager(dataDir, execPath, srv.URL+"/manifest.json", func() {
		restarted.Store(true)
	})

	res, err := mgr.ApplyCoreUpdate(context.Background())
	if err != nil {
		t.Fatalf("ApplyCoreUpdate failed: %v", err)
	}
	if !res.RestartRequired {
		t.Fatal("expected RestartRequired to be true")
	}

	gotBytes, err := os.ReadFile(execPath + ".new")
	if err != nil {
		t.Fatalf("expected .new binary to exist: %v", err)
	}
	if !bytes.Equal(gotBytes, coreBytes) {
		t.Fatal("downloaded .new binary content mismatch")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if restarted.Load() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("expected onRequestRestart callback to be invoked")
}

func TestParseWindowsProxyServer(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891"},
		{"http=127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"socks=127.0.0.1:1080", "socks5://127.0.0.1:1080"},
		{"", ""},
	}
	for _, tc := range cases {
		got := parseWindowsProxyServer(tc.raw)
		gotStr := ""
		if got != nil {
			gotStr = got.String()
		}
		if gotStr != tc.want {
			t.Errorf("parseWindowsProxyServer(%q) = %q; want %q", tc.raw, gotStr, tc.want)
		}
	}
}

func TestHasWebDistOverrideIgnoresOlderVersion(t *testing.T) {
	origVer := version.Version
	version.Version = "1.1.5"
	defer func() { version.Version = origVer }()

	dataDir := t.TempDir()
	mgr := NewManager(dataDir, "", "", nil)
	webDir := mgr.WebDistDir()
	if err := os.MkdirAll(webDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	// 旧版本或同版本热更新缓存应自动跳过
	if err := os.WriteFile(filepath.Join(webDir, "version.json"), []byte(`{"version":"1.1.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if mgr.HasWebDistOverride() {
		t.Fatal("expected older web-dist cache 1.1.0 to be ignored when core is 1.1.5")
	}
	if got := mgr.CurrentFrontendVersion(); got != "1.1.5" {
		t.Fatalf("expected CurrentFrontendVersion=1.1.5, got %s", got)
	}

	if err := os.WriteFile(filepath.Join(webDir, "version.json"), []byte(`{"version":"1.1.5"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if mgr.HasWebDistOverride() {
		t.Fatal("expected equal web-dist cache 1.1.5 to be ignored when core is 1.1.5")
	}

	// 严格更高版本的前端热更新包应当激活
	if err := os.WriteFile(filepath.Join(webDir, "version.json"), []byte(`{"version":"1.1.6"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if !mgr.HasWebDistOverride() {
		t.Fatal("expected newer web-dist cache 1.1.6 to be active")
	}
	if got := mgr.CurrentFrontendVersion(); got != "1.1.6" {
		t.Fatalf("expected CurrentFrontendVersion=1.1.6, got %s", got)
	}
}
