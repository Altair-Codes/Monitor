package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"monitor-server/internal/config"
)

func setupTestAPI(t *testing.T) (*ServerApp, http.Handler, string) {
	t.Helper()
	dataDir := t.TempDir()
	cfgPath := filepath.Join(dataDir, "servers.json")
	cfgMgr, err := config.NewConfigManager(cfgPath)
	if err != nil {
		t.Fatalf("NewConfigManager failed: %v", err)
	}
	app := NewServerApp("standalone", cfgMgr, nil, dataDir)
	return app, SetupRouter(app), cfgPath
}

func TestGetServersNeverExposesSecretsEvenWhenSafeFalse(t *testing.T) {
	app, router, _ := setupTestAPI(t)
	if err := app.Config.Upsert(config.ServerConfig{
		ID:         "srv-1",
		Name:       "生产节点",
		Host:       "10.20.30.40",
		Port:       22,
		User:       "root",
		Password:   "TopSecretPwd#99",
		PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nabcdef\n-----END OPENSSH PRIVATE KEY-----",
		Passphrase: "KeyPass#77",
	}); err != nil {
		t.Fatal(err)
	}

	for _, query := range []string{"", "?safe=true", "?safe=false"} {
		req := httptest.NewRequest(http.MethodGet, "/api/servers"+query, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET /api/servers%s returned %d: %s", query, w.Code, w.Body.String())
		}
		body := w.Body.String()
		for _, leaked := range []string{"TopSecretPwd#99", "abcdef", "KeyPass#77"} {
			if strings.Contains(body, leaked) {
				t.Fatalf("GET /api/servers%s leaked secret %q in body: %s", query, leaked, body)
			}
		}
		if !strings.Contains(body, `"hasPassword":true`) || !strings.Contains(body, `"hasKey":true`) {
			t.Fatalf("GET /api/servers%s missing SafeServerConfig flags: %s", query, body)
		}
	}
}

func TestEncryptedExportPreviewAndImportEndToEnd(t *testing.T) {
	srcApp, srcRouter, _ := setupTestAPI(t)
	if err := srcApp.Config.Upsert(config.ServerConfig{
		ID:         "prod-db",
		Name:       "核心数据库",
		Host:       "172.16.8.10",
		Port:       2222,
		User:       "dbadmin",
		Password:   "DbSecretPass!2026",
		PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nprivkey-body\n-----END OPENSSH PRIVATE KEY-----",
		Passphrase: "Unlock#2026",
		Group:      "核心库",
		Tags:       []string{"PostgreSQL"},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 完整迁移模式若既不设口令也不确认明文风险，必须拒绝导出
	badExportReq, _ := json.Marshal(map[string]any{
		"mode":            "full",
		"includeSettings": true,
	})
	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/servers/export", bytes.NewReader(badExportReq))
	reqBad.Header.Set("Content-Type", "application/json")
	srcRouter.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when exporting full without passphrase/allowPlaintext, got %d: %s", wBad.Code, wBad.Body.String())
	}

	// 2. 设置传输加密口令后导出，导出文本内严禁包含任何明文主机/账号/密码
	encExportReq, _ := json.Marshal(map[string]any{
		"mode":            "full",
		"passphrase":      "MigrateKey#2026",
		"includeSettings": true,
		"settings": map[string]any{
			"hideSensitive":     true,
			"groupByCategory":   false,
			"dashboardViewMode": "compact",
		},
	})
	wEnc := httptest.NewRecorder()
	reqEnc := httptest.NewRequest(http.MethodPost, "/api/servers/export", bytes.NewReader(encExportReq))
	reqEnc.Header.Set("Content-Type", "application/json")
	srcRouter.ServeHTTP(wEnc, reqEnc)
	if wEnc.Code != http.StatusOK {
		t.Fatalf("encrypted export failed (%d): %s", wEnc.Code, wEnc.Body.String())
	}
	var exportResp struct {
		JSON string `json:"json"`
	}
	if err := json.Unmarshal(wEnc.Body.Bytes(), &exportResp); err != nil {
		t.Fatalf("parse export response failed: %v", err)
	}
	for _, secret := range []string{"172.16.8.10", "dbadmin", "DbSecretPass!2026", "privkey-body", "Unlock#2026"} {
		if strings.Contains(exportResp.JSON, secret) {
			t.Fatalf("encrypted export leaked secret %q: %s", secret, exportResp.JSON)
		}
	}
	if !strings.Contains(exportResp.JSON, `"securityMode": "full-encrypted"`) {
		t.Fatalf("expected securityMode full-encrypted, got: %s", exportResp.JSON)
	}

	// 3. 在另一台设备（全新 ConfigManager + Router）预览并导入该加密迁移包
	dstApp, dstRouter, dstCfgPath := setupTestAPI(t)

	// 3a. 无口令预览应提示 needsPassphrase=true
	previewNoPassBody, _ := json.Marshal(map[string]any{"rawJson": exportResp.JSON})
	wNoPass := httptest.NewRecorder()
	reqNoPass := httptest.NewRequest(http.MethodPost, "/api/servers/import-preview", bytes.NewReader(previewNoPassBody))
	reqNoPass.Header.Set("Content-Type", "application/json")
	dstRouter.ServeHTTP(wNoPass, reqNoPass)
	if wNoPass.Code != http.StatusOK {
		t.Fatalf("preview without passphrase returned %d: %s", wNoPass.Code, wNoPass.Body.String())
	}
	var noPassResp struct {
		Encrypted       bool `json:"encrypted"`
		NeedsPassphrase bool `json:"needsPassphrase"`
	}
	_ = json.Unmarshal(wNoPass.Body.Bytes(), &noPassResp)
	if !noPassResp.Encrypted || !noPassResp.NeedsPassphrase {
		t.Fatalf("expected encrypted=true, needsPassphrase=true, got %+v", noPassResp)
	}

	// 3b. 错误口令预览返回 400
	previewBadPassBody, _ := json.Marshal(map[string]any{"rawJson": exportResp.JSON, "passphrase": "WrongPassword"})
	wBadPass := httptest.NewRecorder()
	reqBadPass := httptest.NewRequest(http.MethodPost, "/api/servers/import-preview", bytes.NewReader(previewBadPassBody))
	reqBadPass.Header.Set("Content-Type", "application/json")
	dstRouter.ServeHTTP(wBadPass, reqBadPass)
	if wBadPass.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong passphrase, got %d", wBadPass.Code)
	}

	// 3c. 正确口令预览：返回脱敏列表与设置，但不暴露任何密码/私钥
	previewOkBody, _ := json.Marshal(map[string]any{"rawJson": exportResp.JSON, "passphrase": "MigrateKey#2026"})
	wPreviewOk := httptest.NewRecorder()
	reqPreviewOk := httptest.NewRequest(http.MethodPost, "/api/servers/import-preview", bytes.NewReader(previewOkBody))
	reqPreviewOk.Header.Set("Content-Type", "application/json")
	dstRouter.ServeHTTP(wPreviewOk, reqPreviewOk)
	if wPreviewOk.Code != http.StatusOK {
		t.Fatalf("preview with valid passphrase failed (%d): %s", wPreviewOk.Code, wPreviewOk.Body.String())
	}
	previewStr := wPreviewOk.Body.String()
	for _, secret := range []string{"DbSecretPass!2026", "privkey-body", "Unlock#2026"} {
		if strings.Contains(previewStr, secret) {
			t.Fatalf("import preview exposed secret %q: %s", secret, previewStr)
		}
	}
	if !strings.Contains(previewStr, `"hasCreds":true`) || !strings.Contains(previewStr, `"dashboardViewMode":"compact"`) {
		t.Fatalf("unexpected import preview payload: %s", previewStr)
	}

	// 3d. 执行导入，目标端应完整还原凭据并在磁盘加密落盘
	importBody, _ := json.Marshal(map[string]any{
		"mode":       "merge",
		"rawJson":    exportResp.JSON,
		"passphrase": "MigrateKey#2026",
	})
	wImport := httptest.NewRecorder()
	reqImport := httptest.NewRequest(http.MethodPost, "/api/servers/import", bytes.NewReader(importBody))
	reqImport.Header.Set("Content-Type", "application/json")
	dstRouter.ServeHTTP(wImport, reqImport)
	if wImport.Code != http.StatusOK {
		t.Fatalf("encrypted import failed (%d): %s", wImport.Code, wImport.Body.String())
	}

	restored, ok := dstApp.Config.Get("prod-db")
	if !ok {
		t.Fatalf("imported server prod-db not found in dst ConfigManager")
	}
	if restored.User != "dbadmin" || restored.Password != "DbSecretPass!2026" || restored.Passphrase != "Unlock#2026" {
		t.Fatalf("restored credentials mismatch: %+v", restored)
	}

	diskBytes, err := os.ReadFile(dstCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"dbadmin", "DbSecretPass!2026", "privkey-body", "Unlock#2026"} {
		if strings.Contains(string(diskBytes), secret) {
			t.Fatalf("imported secret leaked in target servers.json: %q", secret)
		}
	}
}

func TestMergeMissingServerCredentialsPreservesEditedFields(t *testing.T) {
	saved := config.ServerConfig{
		ID:         "srv-edit",
		Host:       "10.0.0.1",
		Port:       22,
		User:       "root",
		AuthType:   "password",
		Password:   "SavedSecretPwd",
		PrivateKey: "SavedKey",
		Passphrase: "SavedKeyPass",
	}

	edited := config.ServerConfig{
		ID:   "srv-edit",
		Host: "10.0.0.2", // 修改了主机 IP，但留空密码以沿用本地已加密凭据
		Port: 2222,
		User: "ops",
	}
	mergeMissingServerCredentials(&edited, saved)
	if edited.Host != "10.0.0.2" || edited.Port != 2222 || edited.User != "ops" {
		t.Fatalf("explicitly edited fields overwritten: %+v", edited)
	}
	if edited.Password != "SavedSecretPwd" || edited.PrivateKey != "SavedKey" || edited.Passphrase != "SavedKeyPass" {
		t.Fatalf("blank secret fields were not restored from saved config: %+v", edited)
	}
}
