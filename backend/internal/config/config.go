package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ServerConfig 代表一台受管主机的连接和配置信息
type ServerConfig struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Host          string    `json:"host"`
	Port          int       `json:"port"`
	User          string    `json:"user"`
	AuthType      string    `json:"authType"` // "password" 或 "key"
	Password      string    `json:"password,omitempty"`
	PrivateKey    string    `json:"privateKey,omitempty"`
	Passphrase    string    `json:"passphrase,omitempty"`
	BackupPaths   []string  `json:"backupPaths"`
	BackupCommand string    `json:"backupCommand,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// SafeServerConfig 用于安全返回前端的服务器配置（隐蔽密码与私钥）
type SafeServerConfig struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Host          string    `json:"host"`
	Port          int       `json:"port"`
	User          string    `json:"user"`
	AuthType      string    `json:"authType"`
	HasPassword   bool      `json:"hasPassword"`
	HasKey        bool      `json:"hasKey"`
	BackupPaths   []string  `json:"backupPaths"`
	BackupCommand string    `json:"backupCommand,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (s *ServerConfig) ToSafe() SafeServerConfig {
	return SafeServerConfig{
		ID:            s.ID,
		Name:          s.Name,
		Host:          s.Host,
		Port:          s.Port,
		User:          s.User,
		AuthType:      s.AuthType,
		HasPassword:   s.Password != "",
		HasKey:        s.PrivateKey != "",
		BackupPaths:   s.BackupPaths,
		BackupCommand: s.BackupCommand,
		Tags:          s.Tags,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
}

// ConfigManager 线程安全的服务器配置管理器
type ConfigManager struct {
	mu       sync.RWMutex
	filePath string
	servers  map[string]ServerConfig
}

func NewConfigManager(filePath string) (*ConfigManager, error) {
	cm := &ConfigManager{
		filePath: filePath,
		servers:  make(map[string]ServerConfig),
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

func (cm *ConfigManager) Load() error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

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

	cm.servers = make(map[string]ServerConfig)
	for _, s := range list {
		cm.servers[s.ID] = s
	}
	return nil
}

func (cm *ConfigManager) saveUnlocked() error {
	var list []ServerConfig
	for _, s := range cm.servers {
		list = append(list, s)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cm.filePath, data, 0600)
}

func (cm *ConfigManager) Save() error {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return cm.saveUnlocked()
}

func (cm *ConfigManager) GetAll(safe bool) []interface{} {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	result := make([]interface{}, 0, len(cm.servers))
	for _, s := range cm.servers {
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

	if s.ID == "" {
		s.ID = fmt.Sprintf("srv-%d", time.Now().UnixNano())
		s.CreatedAt = time.Now()
	} else if old, ok := cm.servers[s.ID]; ok {
		s.CreatedAt = old.CreatedAt
		// 保留已有密码/私钥（前端如果未更改传空，则沿用旧凭据）
		if s.Password == "" && old.Password != "" {
			s.Password = old.Password
		}
		if s.PrivateKey == "" && old.PrivateKey != "" {
			s.PrivateKey = old.PrivateKey
		}
	} else {
		s.CreatedAt = time.Now()
	}

	if s.Port <= 0 {
		s.Port = 22
	}
	if s.User == "" {
		s.User = "root"
	}
	s.UpdatedAt = time.Now()

	cm.servers[s.ID] = s
	return cm.saveUnlocked()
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

func (cm *ConfigManager) Import(list []ServerConfig) error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	for _, s := range list {
		if s.ID == "" {
			s.ID = fmt.Sprintf("srv-%d", time.Now().UnixNano())
		}
		if s.Port <= 0 {
			s.Port = 22
		}
		if s.User == "" {
			s.User = "root"
		}
		s.UpdatedAt = time.Now()
		cm.servers[s.ID] = s
	}
	return cm.saveUnlocked()
}
