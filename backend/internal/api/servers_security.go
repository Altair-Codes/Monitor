package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"monitor-server/internal/config"
)

var errExportPassphraseRequired = errors.New("该备份文件已加密，请输入解密口令")

type exportServersRequest struct {
	Mode            string         `json:"mode"`
	MaskHost        bool           `json:"maskHost"`
	ServerIDs       []string       `json:"serverIds"`
	IncludeSettings bool           `json:"includeSettings"`
	Settings        map[string]any `json:"settings"`
	Passphrase      string         `json:"passphrase"`
	AllowPlaintext  bool           `json:"allowPlaintext"`
}

type exportSafeServerItem struct {
	ID              string                  `json:"id"`
	Name            string                  `json:"name"`
	Host            string                  `json:"host"`
	Port            int                     `json:"port"`
	User            string                  `json:"user"`
	AuthType        string                  `json:"authType"`
	Group           string                  `json:"group"`
	Tags            []string                `json:"tags"`
	BackupPaths     []string                `json:"backupPaths"`
	BackupCommand   string                  `json:"backupCommand"`
	AttachmentPaths []config.AttachmentPath `json:"attachmentPaths"`
	SortOrder       int                     `json:"sortOrder"`
}

type exportFullServerItem struct {
	exportSafeServerItem
	Password   string `json:"password,omitempty"`
	PrivateKey string `json:"privateKey,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

type importPreviewServerItem struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	User     string   `json:"user"`
	AuthType string   `json:"authType"`
	Group    string   `json:"group"`
	Tags     []string `json:"tags"`
	HasCreds bool     `json:"hasCreds"`
	Exists   bool     `json:"exists"`
}

type decodedImportBundle struct {
	Mode      string
	Servers   []config.ServerConfig
	Settings  map[string]any
	Encrypted bool
}

func mergeMissingServerCredentials(dst *config.ServerConfig, saved config.ServerConfig) {
	if strings.TrimSpace(dst.Host) == "" {
		dst.Host = saved.Host
	}
	if dst.Port <= 0 {
		dst.Port = saved.Port
	}
	if strings.TrimSpace(dst.User) == "" {
		dst.User = saved.User
	}
	if strings.TrimSpace(dst.AuthType) == "" {
		dst.AuthType = saved.AuthType
	}
	if dst.Password == "" {
		dst.Password = saved.Password
	}
	if dst.PrivateKey == "" {
		dst.PrivateKey = saved.PrivateKey
	}
	if dst.Passphrase == "" {
		dst.Passphrase = saved.Passphrase
	}
}

func buildSafeExportItem(s config.ServerConfig, maskHost bool) exportSafeServerItem {
	host := s.Host
	if maskHost {
		host = "0.0.0.0"
	}
	port := s.Port
	if port <= 0 {
		port = 22
	}
	user := s.User
	if strings.TrimSpace(user) == "" {
		user = "root"
	}
	authType := s.AuthType
	if strings.TrimSpace(authType) == "" {
		authType = "password"
	}
	tags := s.Tags
	if tags == nil {
		tags = []string{}
	}
	backupPaths := s.BackupPaths
	if backupPaths == nil {
		backupPaths = []string{}
	}
	attachmentPaths := s.AttachmentPaths
	if attachmentPaths == nil {
		attachmentPaths = []config.AttachmentPath{}
	}
	return exportSafeServerItem{
		ID:              s.ID,
		Name:            s.Name,
		Host:            host,
		Port:            port,
		User:            user,
		AuthType:        authType,
		Group:           s.Group,
		Tags:            tags,
		BackupPaths:     backupPaths,
		BackupCommand:   s.BackupCommand,
		AttachmentPaths: attachmentPaths,
		SortOrder:       s.SortOrder,
	}
}

func (app *ServerApp) selectServersForExport(serverIDs []string) []config.ServerConfig {
	allRaw := app.Config.GetAll(false)
	var idSet map[string]struct{}
	filterByID := serverIDs != nil
	if filterByID {
		idSet = make(map[string]struct{}, len(serverIDs))
		for _, id := range serverIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				idSet[trimmed] = struct{}{}
			}
		}
	}

	selected := make([]config.ServerConfig, 0, len(allRaw))
	for _, raw := range allRaw {
		item, ok := raw.(config.ServerConfig)
		if !ok {
			continue
		}
		if filterByID {
			if _, ok := idSet[item.ID]; !ok {
				continue
			}
		}
		selected = append(selected, item)
	}
	return selected
}

// handleExportServers 生成脱敏共享或加密迁移 JSON（Schema v2）
func (app *ServerApp) handleExportServers(c *gin.Context) {
	var req exportServersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "safe"
	}
	if mode != "safe" && mode != "full" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "导出模式仅支持 safe 或 full"})
		return
	}

	selected := app.selectServersForExport(req.ServerIDs)
	bundle := map[string]any{
		"schemaVersion": 2,
		"exportedAt":    time.Now().UTC().Format(time.RFC3339),
	}

	start := time.Now()
	auditActionDetail := fmt.Sprintf("%d 台主机 (%s)", len(selected), mode)

	if mode == "safe" {
		safeItems := make([]exportSafeServerItem, 0, len(selected))
		for _, s := range selected {
			safeItems = append(safeItems, buildSafeExportItem(s, req.MaskHost))
		}
		bundle["securityMode"] = "safe"
		bundle["servers"] = safeItems
		if req.IncludeSettings && len(req.Settings) > 0 {
			bundle["settings"] = req.Settings
		}
	} else {
		fullItems := make([]exportFullServerItem, 0, len(selected))
		for _, s := range selected {
			fullItems = append(fullItems, exportFullServerItem{
				exportSafeServerItem: buildSafeExportItem(s, false),
				Password:             s.Password,
				PrivateKey:           s.PrivateKey,
				Passphrase:           s.Passphrase,
			})
		}

		if strings.TrimSpace(req.Passphrase) != "" {
			inner := map[string]any{
				"servers": fullItems,
			}
			if req.IncludeSettings && len(req.Settings) > 0 {
				inner["settings"] = req.Settings
			}
			innerBytes, err := json.Marshal(inner)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			env, err := config.EncryptExportPayload(innerBytes, req.Passphrase)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			bundle["securityMode"] = "full-encrypted"
			bundle["serverCount"] = len(fullItems)
			bundle["encryption"] = env
			auditActionDetail = fmt.Sprintf("%d 台主机 (full-encrypted)", len(selected))
		} else {
			if !req.AllowPlaintext {
				c.JSON(http.StatusBadRequest, gin.H{"error": "完整迁移导出未设置加密口令，请设置传输口令或显式确认明文导出风险"})
				return
			}
			bundle["securityMode"] = "full"
			bundle["servers"] = fullItems
			if req.IncludeSettings && len(req.Settings) > 0 {
				bundle["settings"] = req.Settings
			}
			auditActionDetail = fmt.Sprintf("%d 台主机 (full-plaintext)", len(selected))
		}
	}

	formatted, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	app.Audit.Record("global", "全局配置中心", "export_servers", auditActionDetail, "Web-User", "success", time.Since(start), "", "")
	c.JSON(http.StatusOK, gin.H{
		"data": bundle,
		"json": string(formatted),
	})
}

func decodeImportJSON(raw []byte, passphrase string) (*decodedImportBundle, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("导入内容不能为空")
	}

	if strings.HasPrefix(trimmed, "[") {
		var list []config.ServerConfig
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("JSON 数组解析失败: %w", err)
		}
		return &decodedImportBundle{
			Mode:    "merge",
			Servers: list,
		}, nil
	}

	var doc struct {
		Mode       string                           `json:"mode"`
		RawJSON    string                           `json:"rawJson"`
		Passphrase string                           `json:"passphrase"`
		Servers    []config.ServerConfig            `json:"servers"`
		Settings   map[string]any                   `json:"settings"`
		Encryption *config.ExportEncryptionEnvelope `json:"encryption"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, fmt.Errorf("JSON 语法解析失败: %w", err)
	}

	effectivePass := passphrase
	if effectivePass == "" {
		effectivePass = doc.Passphrase
	}
	effectiveMode := strings.TrimSpace(doc.Mode)
	if effectiveMode == "" {
		effectiveMode = "merge"
	}

	// 新版前端直接透传 rawJson + passphrase + mode
	if strings.TrimSpace(doc.RawJSON) != "" {
		inner, err := decodeImportJSON([]byte(doc.RawJSON), effectivePass)
		if inner != nil {
			inner.Mode = effectiveMode
		}
		return inner, err
	}

	if doc.Encryption != nil {
		if strings.TrimSpace(effectivePass) == "" {
			return &decodedImportBundle{
				Mode:      effectiveMode,
				Encrypted: true,
			}, errExportPassphraseRequired
		}
		plainBytes, err := config.DecryptExportPayload(doc.Encryption, effectivePass)
		if err != nil {
			return &decodedImportBundle{
				Mode:      effectiveMode,
				Encrypted: true,
			}, err
		}
		plainTrimmed := strings.TrimSpace(string(plainBytes))
		if strings.HasPrefix(plainTrimmed, "[") {
			var list []config.ServerConfig
			if err := json.Unmarshal(plainBytes, &list); err != nil {
				return &decodedImportBundle{Encrypted: true}, fmt.Errorf("加密载荷解析失败: %w", err)
			}
			return &decodedImportBundle{
				Mode:      effectiveMode,
				Servers:   list,
				Encrypted: true,
			}, nil
		}
		var inner struct {
			Servers  []config.ServerConfig `json:"servers"`
			Settings map[string]any        `json:"settings"`
		}
		if err := json.Unmarshal(plainBytes, &inner); err != nil || inner.Servers == nil {
			return &decodedImportBundle{Encrypted: true}, errors.New("解密后的备份结构无效，缺少 servers 数组")
		}
		return &decodedImportBundle{
			Mode:      effectiveMode,
			Servers:   inner.Servers,
			Settings:  inner.Settings,
			Encrypted: true,
		}, nil
	}

	if doc.Servers == nil {
		return nil, errors.New("JSON 结构不支持：须为服务器数组，或包含 servers / encryption 的配置对象")
	}

	return &decodedImportBundle{
		Mode:     effectiveMode,
		Servers:  doc.Servers,
		Settings: doc.Settings,
	}, nil
}

func (app *ServerApp) existingServerMatcher() func(candidate config.ServerConfig) bool {
	existingRaw := app.Config.GetAll(false)
	byID := make(map[string]struct{}, len(existingRaw))
	byTuple := make(map[string]struct{}, len(existingRaw))

	tupleKey := func(host string, port int, user, name string) string {
		if port <= 0 {
			port = 22
		}
		if strings.TrimSpace(user) == "" {
			user = "root"
		}
		return fmt.Sprintf("%s|%d|%s|%s", strings.TrimSpace(host), port, strings.TrimSpace(user), strings.TrimSpace(name))
	}

	for _, raw := range existingRaw {
		item, ok := raw.(config.ServerConfig)
		if !ok {
			continue
		}
		if item.ID != "" {
			byID[item.ID] = struct{}{}
		}
		byTuple[tupleKey(item.Host, item.Port, item.User, item.Name)] = struct{}{}
	}

	return func(candidate config.ServerConfig) bool {
		if candidate.ID != "" {
			if _, ok := byID[candidate.ID]; ok {
				return true
			}
		}
		_, ok := byTuple[tupleKey(candidate.Host, candidate.Port, candidate.User, candidate.Name)]
		return ok
	}
}

// handleImportPreview 在服务端完成解析/解密，仅回传脱敏预览信息（不暴露明文密码与私钥）
func (app *ServerApp) handleImportPreview(c *gin.Context) {
	rawBody, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取预览请求失败"})
		return
	}

	decoded, err := decodeImportJSON(rawBody, "")
	if errors.Is(err, errExportPassphraseRequired) {
		c.JSON(http.StatusOK, gin.H{
			"encrypted":       true,
			"needsPassphrase": true,
			"servers":         []importPreviewServerItem{},
			"settings":        nil,
			"added":           0,
			"updated":         0,
		})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	existsFn := app.existingServerMatcher()
	preview := make([]importPreviewServerItem, 0, len(decoded.Servers))
	added := 0
	updated := 0
	for _, s := range decoded.Servers {
		exists := existsFn(s)
		if exists {
			updated++
		} else {
			added++
		}
		port := s.Port
		if port <= 0 {
			port = 22
		}
		user := s.User
		if strings.TrimSpace(user) == "" {
			user = "root"
		}
		authType := s.AuthType
		if strings.TrimSpace(authType) == "" {
			authType = "password"
		}
		tags := s.Tags
		if tags == nil {
			tags = []string{}
		}
		preview = append(preview, importPreviewServerItem{
			ID:       s.ID,
			Name:     s.Name,
			Host:     s.Host,
			Port:     port,
			User:     user,
			AuthType: authType,
			Group:    s.Group,
			Tags:     tags,
			HasCreds: strings.TrimSpace(s.Password) != "" || strings.TrimSpace(s.PrivateKey) != "",
			Exists:   exists,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"encrypted":       decoded.Encrypted,
		"needsPassphrase": false,
		"servers":         preview,
		"settings":        decoded.Settings,
		"added":           added,
		"updated":         updated,
	})
}

// handleImportServers 批量导入服务器配置（兼容明文 JSON 数组、Schema v2 及加密迁移包）
func (app *ServerApp) handleImportServers(c *gin.Context) {
	rawBody, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取导入请求体失败"})
		return
	}

	decoded, err := decodeImportJSON(rawBody, "")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	start := time.Now()
	res, err := app.Config.ImportWithOptions(decoded.Servers, decoded.Mode)
	status := "success"
	errStr := ""
	outSummary := ""
	if err != nil {
		status = "failed"
		errStr = err.Error()
	} else if res != nil {
		outSummary = fmt.Sprintf("mode=%s added=%d updated=%d total=%d encrypted=%v", res.Mode, res.Added, res.Updated, res.Total, decoded.Encrypted)
	}
	app.Audit.Record("global", "全局配置中心", "import_servers", fmt.Sprintf("%d 台主机 (%s)", len(decoded.Servers), decoded.Mode), "Web-User", status, time.Since(start), outSummary, errStr)

	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("导入完成：新增 %d 台、更新 %d 台（当前共 %d 台）", res.Added, res.Updated, res.Total),
		"data":    res,
	})
}
