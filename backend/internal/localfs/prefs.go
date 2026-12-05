package localfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// LocalPreferences 持久化本机下载目录偏好设置
type LocalPreferences struct {
	DownloadDir     string `json:"downloadDir"`
	LastDownloadDir string `json:"lastDownloadDir"`
}

// PreferencesStatus 描述当前本机下载偏好的完整运行状态
type PreferencesStatus struct {
	DownloadDir        string `json:"downloadDir"`
	DownloadDirExists  bool   `json:"downloadDirExists"`
	LastDownloadDir    string `json:"lastDownloadDir"`
	SystemDownloadsDir string `json:"systemDownloadsDir"`
	OS                 string `json:"os"`
}

// PreferencesManager 负责并发安全地读写 local_prefs.json
type PreferencesManager struct {
	mu       sync.RWMutex
	filePath string
	prefs    LocalPreferences
}

// NewPreferencesManager 创建并加载本地偏好管理器
func NewPreferencesManager(dataDir string) (*PreferencesManager, error) {
	resolvedDir := strings.TrimSpace(dataDir)
	if resolvedDir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			resolvedDir = os.TempDir()
		} else {
			resolvedDir = home
		}
	}
	if err := os.MkdirAll(resolvedDir, 0755); err != nil {
		return nil, fmt.Errorf("初始化本地配置目录失败: %w", err)
	}

	m := &PreferencesManager{
		filePath: filepath.Join(resolvedDir, "local_prefs.json"),
	}
	if err := m.load(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *PreferencesManager) load() error {
	data, err := os.ReadFile(m.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("读取本地偏好配置失败: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var parsed LocalPreferences
	if err := json.Unmarshal(data, &parsed); err != nil {
		// 损坏时不阻断启动，退回默认配置
		return nil
	}
	m.prefs = parsed
	return nil
}

func (m *PreferencesManager) saveLocked() error {
	payload, err := json.MarshalIndent(m.prefs, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化本地偏好失败: %w", err)
	}
	dir := filepath.Dir(m.filePath)
	tmpFile, err := os.CreateTemp(dir, ".local_prefs_*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时偏好文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("写入临时偏好文件失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭临时偏好文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, m.filePath); err != nil {
		return fmt.Errorf("更新本地偏好文件失败: %w", err)
	}
	cleanup = false
	return nil
}

// SystemDownloadsDir 解析当前用户的系统默认下载目录，若不存在则回退至用户主目录
func SystemDownloadsDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return os.TempDir()
	}
	downloads := filepath.Join(home, "Downloads")
	if info, statErr := os.Stat(downloads); statErr == nil && info.IsDir() {
		return downloads
	}
	return home
}

// ExpandPath 展开 ~ 前缀并规范化路径
func ExpandPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", errors.New("路径包含非法空字符")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", errors.New("无法解析当前用户主目录")
		}
		if trimmed == "~" {
			trimmed = home
		} else {
			trimmed = filepath.Join(home, trimmed[2:])
		}
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("解析路径失败: %w", err)
	}
	return filepath.Clean(abs), nil
}

func validateWritableDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("目录不存在: %s", dir)
		}
		return fmt.Errorf("无法访问目录 [%s]: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("目标路径不是文件夹: %s", dir)
	}
	probe, err := os.CreateTemp(dir, ".monitor_write_probe_*")
	if err != nil {
		return fmt.Errorf("目录不可写 [%s]: %w", dir, err)
	}
	probePath := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probePath)
	return nil
}

func dirExists(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// GetStatus 返回当前下载偏好状态及目录存在性检查结果
func (m *PreferencesManager) GetStatus() PreferencesStatus {
	m.mu.RLock()
	prefs := m.prefs
	m.mu.RUnlock()

	lastDir := strings.TrimSpace(prefs.LastDownloadDir)
	if !dirExists(lastDir) {
		lastDir = ""
	}

	return PreferencesStatus{
		DownloadDir:        prefs.DownloadDir,
		DownloadDirExists:  dirExists(prefs.DownloadDir),
		LastDownloadDir:    lastDir,
		SystemDownloadsDir: SystemDownloadsDir(),
		OS:                 runtime.GOOS,
	}
}

// SetDownloadDir 更新默认下载目录；传入空字符串时清除默认目录并恢复每次弹窗询问
func (m *PreferencesManager) SetDownloadDir(raw string) (PreferencesStatus, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		m.mu.Lock()
		m.prefs.DownloadDir = ""
		err := m.saveLocked()
		m.mu.Unlock()
		if err != nil {
			return PreferencesStatus{}, err
		}
		return m.GetStatus(), nil
	}

	expanded, err := ExpandPath(trimmed)
	if err != nil {
		return PreferencesStatus{}, err
	}
	if err := validateWritableDir(expanded); err != nil {
		return PreferencesStatus{}, err
	}

	m.mu.Lock()
	m.prefs.DownloadDir = expanded
	err = m.saveLocked()
	m.mu.Unlock()
	if err != nil {
		return PreferencesStatus{}, err
	}
	return m.GetStatus(), nil
}

// SetLastDownloadDir 静默记录上次手动选择的保存目录
func (m *PreferencesManager) SetLastDownloadDir(dir string) {
	expanded, err := ExpandPath(dir)
	if err != nil || expanded == "" || !dirExists(expanded) {
		return
	}
	m.mu.Lock()
	if m.prefs.LastDownloadDir != expanded {
		m.prefs.LastDownloadDir = expanded
		_ = m.saveLocked()
	}
	m.mu.Unlock()
}
