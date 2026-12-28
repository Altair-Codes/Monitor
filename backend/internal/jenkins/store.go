package jenkins

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"monitor-server/internal/config"
)

// JenkinsInstance 保存单个 Jenkins 实例配置与认证信息（落盘时对 username / apiToken 加密）
type JenkinsInstance struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	URL                string    `json:"url"`
	Username           string    `json:"username"`
	APIToken           string    `json:"apiToken,omitempty"`
	InsecureSkipVerify bool      `json:"insecureSkipVerify,omitempty"`
	ServerID           string    `json:"serverId,omitempty"`
	DefaultView        string    `json:"defaultView,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// SafeJenkinsInstance 用于安全返回前端（禁止下发明文 API Token）
type SafeJenkinsInstance struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	URL                string    `json:"url"`
	Username           string    `json:"username"`
	HasToken           bool      `json:"hasToken"`
	InsecureSkipVerify bool      `json:"insecureSkipVerify"`
	ServerID           string    `json:"serverId,omitempty"`
	DefaultView        string    `json:"defaultView,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func (inst JenkinsInstance) ToSafe() SafeJenkinsInstance {
	return SafeJenkinsInstance{
		ID:                 inst.ID,
		Name:               inst.Name,
		URL:                inst.URL,
		Username:           inst.Username,
		HasToken:           inst.APIToken != "",
		InsecureSkipVerify: inst.InsecureSkipVerify,
		ServerID:           inst.ServerID,
		DefaultView:        inst.DefaultView,
		CreatedAt:          inst.CreatedAt,
		UpdatedAt:          inst.UpdatedAt,
	}
}

// NormalizeAndValidateURL 校验并规范化 Jenkins 基础 URL（仅允许 http / https）
func NormalizeAndValidateURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("Jenkins 地址不能为空")
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("无效的 Jenkins URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("Jenkins URL 仅支持 http:// 或 https:// 协议")
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("Jenkins URL 缺少主机地址")
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	clean := strings.TrimRight(parsed.String(), "/")
	return clean, nil
}

// Store 管理本地 Jenkins 实例配置的线程安全与加密持久化
type Store struct {
	mu        sync.RWMutex
	filePath  string
	vault     *config.Vault
	instances map[string]JenkinsInstance
}

func NewStore(filePath string, vault *config.Vault) (*Store, error) {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("创建 Jenkins 配置目录失败: %w", err)
	}
	if vault == nil {
		v, err := config.NewVaultForDir(dir)
		if err != nil {
			return nil, fmt.Errorf("初始化 Jenkins 凭据加密库失败: %w", err)
		}
		vault = v
	}
	s := &Store{
		filePath:  filePath,
		vault:     vault,
		instances: make(map[string]JenkinsInstance),
	}
	if _, err := os.Stat(filePath); err == nil {
		if err := s.loadUnlocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) loadUnlocked() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var list []JenkinsInstance
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("解析 jenkins_instances.json 失败: %w", err)
	}
	next := make(map[string]JenkinsInstance, len(list))
	migrated := false
	for _, item := range list {
		userPlain, userWasPlain, err := s.vault.DecryptField("jenkins_username", item.Username)
		if err != nil {
			return fmt.Errorf("解密 Jenkins 实例 [%s] 用户名失败: %w", item.ID, err)
		}
		tokPlain, tokWasPlain, err := s.vault.DecryptField("jenkins_apiToken", item.APIToken)
		if err != nil {
			return fmt.Errorf("解密 Jenkins 实例 [%s] API Token 失败: %w", item.ID, err)
		}
		item.Username = userPlain
		item.APIToken = tokPlain
		if userWasPlain || tokWasPlain {
			migrated = true
		}
		next[item.ID] = item
	}
	s.instances = next
	if migrated {
		return s.saveUnlocked()
	}
	return nil
}

func (s *Store) saveUnlocked() error {
	ordered := s.sortedListUnlocked()
	encList := make([]JenkinsInstance, len(ordered))
	for i, item := range ordered {
		clone := item
		encUser, err := s.vault.EncryptField("jenkins_username", clone.Username)
		if err != nil {
			return fmt.Errorf("加密 Jenkins 实例 [%s] 用户名失败: %w", clone.ID, err)
		}
		encTok, err := s.vault.EncryptField("jenkins_apiToken", clone.APIToken)
		if err != nil {
			return fmt.Errorf("加密 Jenkins 实例 [%s] API Token 失败: %w", clone.ID, err)
		}
		clone.Username = encUser
		clone.APIToken = encTok
		encList[i] = clone
	}
	data, err := json.MarshalIndent(encList, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.filePath)
	tmpFile, err := os.CreateTemp(dir, ".jenkins.*.tmp")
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
	if err := os.Rename(tmpName, s.filePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (s *Store) sortedListUnlocked() []JenkinsInstance {
	list := make([]JenkinsInstance, 0, len(s.instances))
	for _, item := range s.instances {
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Name != list[j].Name {
			return list[i].Name < list[j].Name
		}
		return list[i].ID < list[j].ID
	})
	return list
}

func extractURLHostname(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(u.Hostname()))
}

// BelongsToServer 判断 Jenkins 实例是否归属于指定受控主机：
// - serverID 为空表示全局视图，返回全部实例；
// - 实例已显式绑定 ServerID 时，严格仅当 ServerID 一致才匹配，绝不跨主机串载；
// - 实例未绑定 ServerID 时，仅当 URL 主机名与目标服务器 Host 精确一致才归属该主机。
func BelongsToServer(inst SafeJenkinsInstance, serverID, serverHost string) bool {
	sid := strings.TrimSpace(serverID)
	if sid == "" {
		return true
	}
	boundID := strings.TrimSpace(inst.ServerID)
	if boundID != "" {
		return boundID == sid
	}
	host := strings.ToLower(strings.TrimSpace(serverHost))
	if host == "" {
		return false
	}
	return extractURLHostname(inst.URL) == host
}

func (s *Store) ListSafe() []SafeJenkinsInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ordered := s.sortedListUnlocked()
	out := make([]SafeJenkinsInstance, len(ordered))
	for i, item := range ordered {
		out[i] = item.ToSafe()
	}
	return out
}

func (s *Store) ListSafeForServer(serverID, serverHost string) []SafeJenkinsInstance {
	all := s.ListSafe()
	if strings.TrimSpace(serverID) == "" {
		return all
	}
	filtered := make([]SafeJenkinsInstance, 0, len(all))
	for _, item := range all {
		if BelongsToServer(item, serverID, serverHost) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (s *Store) Get(id string) (JenkinsInstance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.instances[strings.TrimSpace(id)]
	return item, ok
}

func (s *Store) Upsert(inst JenkinsInstance) (SafeJenkinsInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cleanURL, err := NormalizeAndValidateURL(inst.URL)
	if err != nil {
		return SafeJenkinsInstance{}, err
	}
	inst.URL = cleanURL
	inst.Name = strings.TrimSpace(inst.Name)
	inst.Username = strings.TrimSpace(inst.Username)
	inst.APIToken = strings.TrimSpace(inst.APIToken)
	inst.ServerID = strings.TrimSpace(inst.ServerID)
	inst.DefaultView = strings.TrimSpace(inst.DefaultView)
	if inst.Name == "" {
		return SafeJenkinsInstance{}, errors.New("Jenkins 实例名称不能为空")
	}

	now := time.Now()
	if inst.ID == "" {
		inst.ID = fmt.Sprintf("jk-%d", now.UnixNano())
		inst.CreatedAt = now
	} else if old, ok := s.instances[inst.ID]; ok {
		inst.CreatedAt = old.CreatedAt
		if inst.APIToken == "" {
			inst.APIToken = old.APIToken
		}
	} else {
		inst.CreatedAt = now
	}
	inst.UpdatedAt = now
	s.instances[inst.ID] = inst

	if err := s.saveUnlocked(); err != nil {
		return SafeJenkinsInstance{}, err
	}
	return inst.ToSafe(), nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id = strings.TrimSpace(id)
	if _, ok := s.instances[id]; !ok {
		return errors.New("Jenkins 实例不存在")
	}
	delete(s.instances, id)
	return s.saveUnlocked()
}
