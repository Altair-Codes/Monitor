package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// AttachmentPath 定义服务器上的附件存储目录配置（例如 FastDFS data 目录）
type AttachmentPath struct {
	Name string `json:"name,omitempty"`
	Path string `json:"path"`
}

// ServerConfig 代表一台受管主机的连接和配置信息
type ServerConfig struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Host            string           `json:"host"`
	Port            int              `json:"port"`
	User            string           `json:"user"`
	AuthType        string           `json:"authType"` // "password" 或 "key"
	Password        string           `json:"password,omitempty"`
	PrivateKey      string           `json:"privateKey,omitempty"`
	Passphrase      string           `json:"passphrase,omitempty"`
	BackupPaths     []string         `json:"backupPaths"`
	BackupCommand   string           `json:"backupCommand,omitempty"`
	AttachmentPaths []AttachmentPath `json:"attachmentPaths,omitempty"`
	Group           string           `json:"group,omitempty"`
	Tags            []string         `json:"tags,omitempty"`
	SortOrder       int              `json:"sortOrder,omitempty"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

// SafeServerConfig 用于安全返回前端的服务器配置（隐蔽密码与私钥）
type SafeServerConfig struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Host            string           `json:"host"`
	Port            int              `json:"port"`
	User            string           `json:"user"`
	AuthType        string           `json:"authType"`
	HasPassword     bool             `json:"hasPassword"`
	HasKey          bool             `json:"hasKey"`
	BackupPaths     []string         `json:"backupPaths"`
	BackupCommand   string           `json:"backupCommand,omitempty"`
	AttachmentPaths []AttachmentPath `json:"attachmentPaths,omitempty"`
	Group           string           `json:"group,omitempty"`
	Tags            []string         `json:"tags,omitempty"`
	SortOrder       int              `json:"sortOrder,omitempty"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

type ImportResult struct {
	Mode    string `json:"mode"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Total   int    `json:"total"`
}

func (s *ServerConfig) ToSafe() SafeServerConfig {
	return SafeServerConfig{
		ID:              s.ID,
		Name:            s.Name,
		Host:            s.Host,
		Port:            s.Port,
		User:            s.User,
		AuthType:        s.AuthType,
		HasPassword:     s.Password != "",
		HasKey:          s.PrivateKey != "",
		BackupPaths:     s.BackupPaths,
		BackupCommand:   s.BackupCommand,
		AttachmentPaths: s.AttachmentPaths,
		Group:           s.Group,
		Tags:            s.Tags,
		SortOrder:       s.SortOrder,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
	}
}

// NormalizeAttachmentPaths 清洗并按路径去重服务器附件存储目录配置
func NormalizeAttachmentPaths(rawPaths []AttachmentPath) []AttachmentPath {
	if len(rawPaths) == 0 {
		return nil
	}
	clean := make([]AttachmentPath, 0, len(rawPaths))
	seen := make(map[string]struct{}, len(rawPaths))
	for _, item := range rawPaths {
		p := strings.TrimSpace(item.Path)
		if p == "" || strings.ContainsRune(p, '\x00') {
			continue
		}
		p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
		if !strings.HasPrefix(p, "/") {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		clean = append(clean, AttachmentPath{
			Name: strings.TrimSpace(item.Name),
			Path: p,
		})
	}
	return clean
}

func normalizeServerConfig(s ServerConfig) ServerConfig {
	s.Name = strings.TrimSpace(s.Name)
	s.Host = strings.TrimSpace(s.Host)
	s.User = strings.TrimSpace(s.User)
	s.Group = strings.TrimSpace(s.Group)
	s.BackupCommand = strings.TrimSpace(s.BackupCommand)
	if s.Port <= 0 {
		s.Port = 22
	}
	if s.User == "" {
		s.User = "root"
	}
	if s.AuthType == "" {
		if s.PrivateKey != "" {
			s.AuthType = "key"
		} else {
			s.AuthType = "password"
		}
	}
	if len(s.Tags) > 0 {
		cleanTags := make([]string, 0, len(s.Tags))
		seen := make(map[string]struct{}, len(s.Tags))
		for _, raw := range s.Tags {
			t := strings.TrimSpace(raw)
			if t == "" {
				continue
			}
			if _, ok := seen[t]; ok {
				continue
			}
			seen[t] = struct{}{}
			cleanTags = append(cleanTags, t)
		}
		s.Tags = cleanTags
	}
	s.AttachmentPaths = NormalizeAttachmentPaths(s.AttachmentPaths)
	return s
}

func effectiveSortGroup(s ServerConfig) string {
	if g := strings.TrimSpace(s.Group); g != "" {
		return g
	}
	if len(s.Tags) > 0 {
		if t := strings.TrimSpace(s.Tags[0]); t != "" {
			return t
		}
	}
	return ""
}

// ConfigManager 线程安全的服务器配置管理器
type ConfigManager struct {
	mu       sync.RWMutex
	filePath string
	servers  map[string]ServerConfig
	vault    *Vault
}

func secretFieldPtrs(s *ServerConfig) []struct {
	name string
	ptr  *string
} {
	return []struct {
		name string
		ptr  *string
	}{
		{name: "user", ptr: &s.User},
		{name: "password", ptr: &s.Password},
		{name: "privateKey", ptr: &s.PrivateKey},
		{name: "passphrase", ptr: &s.Passphrase},
	}
}

func (cm *ConfigManager) decryptServerSecrets(s *ServerConfig) (bool, error) {
	migrated := false
	for _, f := range secretFieldPtrs(s) {
		plain, wasPlain, err := cm.vault.DecryptField(f.name, *f.ptr)
		if err != nil {
			return false, fmt.Errorf("解密服务器 [%s] 字段 %s 失败: %w", s.ID, f.name, err)
		}
		*f.ptr = plain
		if wasPlain {
			migrated = true
		}
	}
	return migrated, nil
}

func (cm *ConfigManager) encryptServerSecrets(s *ServerConfig) error {
	for _, f := range secretFieldPtrs(s) {
		enc, err := cm.vault.EncryptField(f.name, *f.ptr)
		if err != nil {
			return fmt.Errorf("加密服务器 [%s] 字段 %s 失败: %w", s.ID, f.name, err)
		}
		*f.ptr = enc
	}
	return nil
}

func NewConfigManager(filePath string) (*ConfigManager, error) {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("创建配置目录失败: %w", err)
	}
	vault, err := NewVaultForDir(dir)
	if err != nil {
		return nil, fmt.Errorf("初始化凭据加密密钥库失败: %w", err)
	}
	return NewConfigManagerWithVault(filePath, vault)
}

// NewConfigManagerWithVault 使用指定的 Vault 实例初始化配置管理器（便于测试密钥切换与故障隔离）
func NewConfigManagerWithVault(filePath string, vault *Vault) (*ConfigManager, error) {
	if vault == nil {
		return NewConfigManager(filePath)
	}
	cm := &ConfigManager{
		filePath: filePath,
		servers:  make(map[string]ServerConfig),
		vault:    vault,
	}

	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("创建配置目录失败: %w", err)
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		// 初始化空配置文件
		if err := cm.saveUnlocked(); err != nil {
			return nil, err
		}
	} else {
		if err := cm.Load(); err != nil {
			return nil, err
		}
	}

	return cm, nil
}

// Vault 返回当前配置管理器使用的本地 AES-256-GCM 凭据加密库，供其他模块复用
func (cm *ConfigManager) Vault() *Vault {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.vault
}

func (cm *ConfigManager) Load() error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if cm.vault == nil {
		vault, err := NewVaultForDir(filepath.Dir(cm.filePath))
		if err != nil {
			return fmt.Errorf("初始化凭据加密密钥库失败: %w", err)
		}
		cm.vault = vault
	}

	data, err := os.ReadFile(cm.filePath)
	if err != nil {
		return err
	}

	var list []ServerConfig
	if len(data) > 0 {
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("解析 servers.json 失败: %w", err)
		}
	}

	nextServers := make(map[string]ServerConfig, len(list))
	needsMigration := false
	for _, s := range list {
		wasPlain, err := cm.decryptServerSecrets(&s)
		if err != nil {
			return err
		}
		if wasPlain {
			needsMigration = true
		}
		nextServers[s.ID] = s
	}

	cm.servers = nextServers
	if needsMigration {
		if err := cm.saveUnlocked(); err != nil {
			return fmt.Errorf("自动升级加密 servers.json 失败: %w", err)
		}
	}
	return nil
}

func (cm *ConfigManager) sortedListUnlocked() []ServerConfig {
	list := make([]ServerConfig, 0, len(cm.servers))
	for _, s := range cm.servers {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		hasOrderI := list[i].SortOrder > 0
		hasOrderJ := list[j].SortOrder > 0
		if hasOrderI != hasOrderJ {
			// 已拖动自定义排序的主机优先按自定义顺序排列
			return hasOrderI
		}
		if hasOrderI && list[i].SortOrder != list[j].SortOrder {
			return list[i].SortOrder < list[j].SortOrder
		}
		gi := effectiveSortGroup(list[i])
		gj := effectiveSortGroup(list[j])
		if (gi == "") != (gj == "") {
			// 有分组的服务器排在前面，"未分组"统一殿后
			return gi != ""
		}
		if gi != gj {
			return gi < gj
		}
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		return list[i].ID < list[j].ID
	})
	return list
}

func (cm *ConfigManager) saveUnlocked() error {
	if cm.vault == nil {
		vault, err := NewVaultForDir(filepath.Dir(cm.filePath))
		if err != nil {
			return fmt.Errorf("初始化凭据加密密钥库失败: %w", err)
		}
		cm.vault = vault
	}

	list := cm.sortedListUnlocked()
	encryptedList := make([]ServerConfig, len(list))
	for i, s := range list {
		clone := s
		if err := cm.encryptServerSecrets(&clone); err != nil {
			return err
		}
		encryptedList[i] = clone
	}
	data, err := json.MarshalIndent(encryptedList, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(cm.filePath)
	tmpFile, err := os.CreateTemp(dir, ".servers.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, cm.filePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (cm *ConfigManager) Save() error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return cm.saveUnlocked()
}

func (cm *ConfigManager) GetAll(safe bool) []interface{} {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	ordered := cm.sortedListUnlocked()
	result := make([]interface{}, 0, len(ordered))
	for _, s := range ordered {
		if safe {
			result = append(result, s.ToSafe())
		} else {
			result = append(result, s)
		}
	}
	return result
}

func (cm *ConfigManager) Get(id string) (ServerConfig, bool) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	s, ok := cm.servers[id]
	return s, ok
}

func (cm *ConfigManager) Upsert(s ServerConfig) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	s = normalizeServerConfig(s)
	now := time.Now()
	maxSortOrder := 0
	for _, existingSrv := range cm.servers {
		if existingSrv.SortOrder > maxSortOrder {
			maxSortOrder = existingSrv.SortOrder
		}
	}

	if s.ID == "" {
		s.ID = fmt.Sprintf("srv-%d", now.UnixNano())
		s.CreatedAt = now
		if s.SortOrder <= 0 && maxSortOrder > 0 {
			s.SortOrder = maxSortOrder + 1
		}
	} else if old, ok := cm.servers[s.ID]; ok {
		s.CreatedAt = old.CreatedAt
		// 保留已有密码/私钥与自定义排序（前端未修改传空或 0 时沿用旧值）
		if s.Password == "" && old.Password != "" {
			s.Password = old.Password
		}
		if s.PrivateKey == "" && old.PrivateKey != "" {
			s.PrivateKey = old.PrivateKey
		}
		if s.Passphrase == "" && old.Passphrase != "" {
			s.Passphrase = old.Passphrase
		}
		if s.SortOrder <= 0 && old.SortOrder > 0 {
			s.SortOrder = old.SortOrder
		}
	} else {
		s.CreatedAt = now
		if s.SortOrder <= 0 && maxSortOrder > 0 {
			s.SortOrder = maxSortOrder + 1
		}
	}

	s.UpdatedAt = now
	cm.servers[s.ID] = s
	return cm.saveUnlocked()
}

// Reorder 按照 orderedIDs 持久化更新主机排序（局部筛选拖动时其余主机按原相对顺序自动顺延）
func (cm *ConfigManager) Reorder(orderedIDs []string) ([]SafeServerConfig, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if len(cm.servers) == 0 {
		return []SafeServerConfig{}, nil
	}

	fullOrder := make([]string, 0, len(cm.servers))
	seen := make(map[string]struct{}, len(cm.servers))
	matched := 0

	for _, rawID := range orderedIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, ok := cm.servers[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		fullOrder = append(fullOrder, id)
		matched++
	}

	if matched == 0 {
		return nil, errors.New("未包含任何有效主机 ID")
	}

	// 将不在本次请求中的主机（如筛选态隐藏的主机）按当前顺序追加至末尾，确保零丢失
	for _, existingSrv := range cm.sortedListUnlocked() {
		if _, ok := seen[existingSrv.ID]; ok {
			continue
		}
		seen[existingSrv.ID] = struct{}{}
		fullOrder = append(fullOrder, existingSrv.ID)
	}

	now := time.Now()
	for idx, id := range fullOrder {
		srv := cm.servers[id]
		srv.SortOrder = idx + 1
		srv.UpdatedAt = now
		cm.servers[id] = srv
	}

	if err := cm.saveUnlocked(); err != nil {
		return nil, err
	}

	result := make([]SafeServerConfig, 0, len(fullOrder))
	for _, id := range fullOrder {
		srv := cm.servers[id]
		result = append(result, srv.ToSafe())
	}
	return result, nil
}

func (cm *ConfigManager) Delete(id string) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if _, ok := cm.servers[id]; !ok {
		return errors.New("服务器不存在")
	}
	delete(cm.servers, id)
	return cm.saveUnlocked()
}

// UpdateAttachmentPaths 单独更新指定主机的附件存储目录配置（保留已有 SSH 凭据）
func (cm *ConfigManager) UpdateAttachmentPaths(id string, paths []AttachmentPath) (*SafeServerConfig, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	s, ok := cm.servers[id]
	if !ok {
		return nil, errors.New("服务器不存在")
	}
	s.AttachmentPaths = NormalizeAttachmentPaths(paths)
	s.UpdatedAt = time.Now()
	cm.servers[id] = s
	if err := cm.saveUnlocked(); err != nil {
		return nil, err
	}
	safe := s.ToSafe()
	return &safe, nil
}

func (cm *ConfigManager) ImportWithOptions(list []ServerConfig, mode string) (*ImportResult, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cleanMode := strings.ToLower(strings.TrimSpace(mode))
	if cleanMode == "" {
		cleanMode = "merge"
	}
	if cleanMode != "merge" && cleanMode != "replace" {
		return nil, fmt.Errorf("不支持的导入模式: %s（仅支持 merge 或 replace）", mode)
	}

	existing := cm.servers
	nextMap := make(map[string]ServerConfig, len(existing)+len(list))
	if cleanMode == "merge" {
		for id, srv := range existing {
			nextMap[id] = srv
		}
	}

	// 建立 Host+Port+User+Name -> ID 辅助索引，方便脱敏模板或无 ID 导入时自动合并已有主机
	findMatchedID := func(candidate ServerConfig) string {
		if candidate.ID != "" {
			if _, ok := existing[candidate.ID]; ok {
				return candidate.ID
			}
		}
		for id, old := range existing {
			if old.Host == candidate.Host && old.Port == candidate.Port && old.User == candidate.User && old.Name == candidate.Name {
				return id
			}
		}
		return ""
	}

	added := 0
	updated := 0
	for idx, raw := range list {
		s := normalizeServerConfig(raw)
		now := time.Now().Add(time.Duration(idx) * time.Nanosecond)
		matchedID := findMatchedID(s)
		if matchedID != "" {
			old := existing[matchedID]
			s.ID = matchedID
			if !old.CreatedAt.IsZero() {
				s.CreatedAt = old.CreatedAt
			} else {
				s.CreatedAt = now
			}
			// 若导入文件为脱敏配置（未带密码/私钥），自动沿用本机已存凭据
			if s.Password == "" && old.Password != "" {
				s.Password = old.Password
			}
			if s.PrivateKey == "" && old.PrivateKey != "" {
				s.PrivateKey = old.PrivateKey
			}
			if s.Passphrase == "" && old.Passphrase != "" {
				s.Passphrase = old.Passphrase
			}
			if s.SortOrder <= 0 && old.SortOrder > 0 {
				s.SortOrder = old.SortOrder
			}
			updated++
		} else {
			if s.ID == "" {
				s.ID = fmt.Sprintf("srv-%d", now.UnixNano())
			}
			if s.CreatedAt.IsZero() {
				s.CreatedAt = now
			}
			added++
		}
		s.UpdatedAt = now
		nextMap[s.ID] = s
	}

	cm.servers = nextMap
	if err := cm.saveUnlocked(); err != nil {
		return nil, err
	}
	return &ImportResult{
		Mode:    cleanMode,
		Added:   added,
		Updated: updated,
		Total:   len(nextMap),
	}, nil
}

func (cm *ConfigManager) Import(list []ServerConfig) error {
	_, err := cm.ImportWithOptions(list, "merge")
	return err
}
