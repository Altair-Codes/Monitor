package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"monitor-server/internal/config"
)

func TestLocalPreferencesAndSaveContentEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	downloadDir := t.TempDir()
	cfgPath := filepath.Join(dataDir, "servers.json")
	cfgMgr, err := config.NewConfigManager(cfgPath)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 远程 server 模式下应当返回 supported=false 且拒绝写入
	serverApp := NewServerApp("server", cfgMgr, nil, dataDir)
	serverRouter := SetupRouter(serverApp)

	req := httptest.NewRequest(http.MethodGet, "/api/local/preferences", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	w := httptest.NewRecorder()
	serverRouter.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/local/preferences in server mode, got %d", w.Code)
	}
	var srvResp struct {
		Supported bool `json:"supported"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &srvResp); err != nil || srvResp.Supported {
		t.Fatalf("expected supported=false in server mode, got %s", w.Body.String())
	}

	// 2. standalone 模式 + loopback 请求正常读写默认目录并原子保存文本
	app := NewServerApp("standalone", cfgMgr, nil, dataDir)
	r := SetupRouter(app)

	putBody, _ := json.Marshal(map[string]string{"downloadDir": downloadDir})
	putReq := httptest.NewRequest(http.MethodPut, "/api/local/preferences", bytes.NewReader(putBody))
	putReq.Header.Set("Content-Type", "application/json")
	putReq.RemoteAddr = "127.0.0.1:54321"
	putW := httptest.NewRecorder()
	r.ServeHTTP(putW, putReq)
	if putW.Code != http.StatusOK {
		t.Fatalf("PUT /api/local/preferences failed (%d): %s", putW.Code, putW.Body.String())
	}

	// 非环回地址必须被拒绝
	remoteReq := httptest.NewRequest(http.MethodGet, "/api/local/preferences", nil)
	remoteReq.RemoteAddr = "203.0.113.10:54321"
	remoteW := httptest.NewRecorder()
	r.ServeHTTP(remoteW, remoteReq)
	var nonLoopResp struct {
		Supported bool `json:"supported"`
	}
	_ = json.Unmarshal(remoteW.Body.Bytes(), &nonLoopResp)
	if nonLoopResp.Supported {
		t.Fatalf("expected non-loopback client to be rejected")
	}

	// 保存配置内容到默认目录
	saveBody, _ := json.Marshal(map[string]string{
		"fileName": "servers.json",
		"content":  `{"ok":true}`,
		"saveDir":  downloadDir,
	})
	saveReq := httptest.NewRequest(http.MethodPost, "/api/local/save-content", bytes.NewReader(saveBody))
	saveReq.Header.Set("Content-Type", "application/json")
	saveReq.RemoteAddr = "127.0.0.1:54321"
	saveW := httptest.NewRecorder()
	r.ServeHTTP(saveW, saveReq)
	if saveW.Code != http.StatusOK {
		t.Fatalf("POST /api/local/save-content failed (%d): %s", saveW.Code, saveW.Body.String())
	}

	var saveResp struct {
		Data struct {
			SavedPath string `json:"savedPath"`
			FileName  string `json:"fileName"`
			Size      int64  `json:"size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saveW.Body.Bytes(), &saveResp); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(saveResp.Data.SavedPath)
	if err != nil || string(raw) != `{"ok":true}` {
		t.Fatalf("saved content mismatch: %q, err=%v", string(raw), err)
	}

	// 验证 /api/transfers 在 server 模式与 standalone 环回模式权限控制
	srvTxReq := httptest.NewRequest(http.MethodGet, "/api/transfers", nil)
	srvTxReq.RemoteAddr = "127.0.0.1:54321"
	srvTxW := httptest.NewRecorder()
	serverRouter.ServeHTTP(srvTxW, srvTxReq)
	var srvTxBody struct {
		Supported bool `json:"supported"`
	}
	_ = json.Unmarshal(srvTxW.Body.Bytes(), &srvTxBody)
	if srvTxBody.Supported {
		t.Fatalf("expected transfers supported=false in server mode")
	}

	localTxReq := httptest.NewRequest(http.MethodGet, "/api/transfers", nil)
	localTxReq.RemoteAddr = "127.0.0.1:54321"
	localTxW := httptest.NewRecorder()
	r.ServeHTTP(localTxW, localTxReq)
	var localTxBody struct {
		Supported bool  `json:"supported"`
		Data      []any `json:"data"`
	}
	if err := json.Unmarshal(localTxW.Body.Bytes(), &localTxBody); err != nil || !localTxBody.Supported {
		t.Fatalf("expected transfers supported=true in standalone loopback mode, got %s", localTxW.Body.String())
	}
}
