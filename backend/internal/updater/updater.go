package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"monitor-server/internal/version"
)

// ExitCodeRestartForUpdate 通知桌面外壳进行二进制原子替换并立即热重启的约定退出码
const ExitCodeRestartForUpdate = 42

const DefaultManifestURL = "https://github.com/Altair-Codes/Monitor/releases/latest/download/manifest.json"

type AssetInfo struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ReleaseEntry 描述单个版本的升级公告条目（供跨版本更新展示历史摘要）
type ReleaseEntry struct {
	Version string `json:"version"`
	Date    string `json:"date,omitempty"`
	Notes   string `json:"notes"`
}

type Manifest struct {
	Version         string               `json:"version"`
	FrontendVersion string               `json:"frontendVersion"`
	ReleaseNotes    string               `json:"releaseNotes"`
	RecentReleases  []ReleaseEntry       `json:"recentReleases,omitempty"`
	PublishedAt     string               `json:"publishedAt"`
	Assets          map[string]AssetInfo `json:"assets"`
}

type UpdateInfo struct {
	Version          string `json:"version"`
	FrontendVersion  string `json:"frontendVersion"`
	Commit           string `json:"commit"`
	BuildTime        string `json:"buildTime"`
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	Platform         string `json:"platform"`
	HasWebOverride   bool   `json:"hasWebOverride"`
	ManifestURL      string `json:"manifestUrl"`
	Repo             string `json:"repo"`
	DataDir          string `json:"dataDir"`
	UpdateSupported  bool   `json:"updateSupported"`
}

type CheckResult struct {
	CurrentVersion         string         `json:"currentVersion"`
	CurrentFrontendVersion string         `json:"currentFrontendVersion"`
	LatestVersion          string         `json:"latestVersion"`
	LatestFrontendVersion  string         `json:"latestFrontendVersion"`
	HasCoreUpdate          bool           `json:"hasCoreUpdate"`
	HasFrontendUpdate      bool           `json:"hasFrontendUpdate"`
	ReleaseNotes           string         `json:"releaseNotes"`
	RecentReleases         []ReleaseEntry `json:"recentReleases,omitempty"`
	PublishedAt            string         `json:"publishedAt"`
	Platform               string         `json:"platform"`
	CoreAsset              *AssetInfo     `json:"coreAsset,omitempty"`
	FrontendAsset          *AssetInfo     `json:"frontendAsset,omitempty"`
}

type ApplyResult struct {
	Target          string `json:"target"`
	NewVersion      string `json:"newVersion"`
	RestartRequired bool   `json:"restartRequired"`
	Message         string `json:"message"`
}

type frontendVersionMeta struct {
	Version   string `json:"version"`
	UpdatedAt string `json:"updatedAt"`
}

type Manager struct {
	mu               sync.Mutex
	dataDir          string
	execPath         string
	manifestURL      string
	httpClient       *http.Client
	onRequestRestart func()
}

func NewManager(dataDir, execPath, manifestURL string, onRequestRestart func()) *Manager {
	if strings.TrimSpace(manifestURL) == "" {
		if envURL := strings.TrimSpace(os.Getenv("MONITOR_UPDATE_MANIFEST_URL")); envURL != "" {
			manifestURL = envURL
		} else {
			manifestURL = DefaultManifestURL
		}
	}
	if strings.TrimSpace(execPath) == "" {
		if exe, err := os.Executable(); err == nil {
			execPath = exe
		}
	}
	return &Manager{
		dataDir:     dataDir,
		execPath:    execPath,
		manifestURL: manifestURL,
		httpClient: &http.Client{
			// 不设置全局固定 Timeout，避免截断 20MB+ 核心安装包下载，具体超时由每次请求的 context 控制
			Timeout: 0,
			Transport: &http.Transport{
				Proxy:                 resolveSystemProxyFunc(),
				DisableKeepAlives:     true, // 禁用长连接复用，彻底规避代理节点回收空闲连接导致的 EOF 断连
				ForceAttemptHTTP2:     false,
				IdleConnTimeout:       15 * time.Second,
				TLSHandshakeTimeout:   15 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		},
		onRequestRestart: onRequestRestart,
	}
}

var (
	darwinProxyMu      sync.Mutex
	darwinProxyCached  *url.URL
	darwinProxyExpires time.Time
)

func resolveSystemProxyFunc() func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if envProxy, err := http.ProxyFromEnvironment(req); err == nil && envProxy != nil {
			return envProxy, nil
		}
		host := strings.ToLower(req.URL.Hostname())
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return nil, nil
		}
		switch runtime.GOOS {
		case "darwin":
			return getDarwinSystemProxy(), nil
		case "windows":
			return getWindowsSystemProxy(), nil
		default:
			return nil, nil
		}
	}
}

func getDarwinSystemProxy() *url.URL {
	darwinProxyMu.Lock()
	defer darwinProxyMu.Unlock()

	if time.Now().Before(darwinProxyExpires) {
		return darwinProxyCached
	}
	darwinProxyExpires = time.Now().Add(30 * time.Second)
	darwinProxyCached = nil

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil {
		return nil
	}
	darwinProxyCached = parseScutilProxyOutput(string(out))
	return darwinProxyCached
}

func invalidateSystemProxyCache() {
	darwinProxyMu.Lock()
	darwinProxyExpires = time.Time{}
	darwinProxyMu.Unlock()
}

func isRetryableNetErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "connection refused")
}

func parseScutilProxyOutput(out string) *url.URL {
	kv := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		kv[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}

	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
		if u, err := url.Parse(fmt.Sprintf("http://%s:%s", kv["HTTPSProxy"], kv["HTTPSPort"])); err == nil {
			return u
		}
	}
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
		if u, err := url.Parse(fmt.Sprintf("http://%s:%s", kv["HTTPProxy"], kv["HTTPPort"])); err == nil {
			return u
		}
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" && kv["SOCKSPort"] != "" {
		if u, err := url.Parse(fmt.Sprintf("socks5://%s:%s", kv["SOCKSProxy"], kv["SOCKSPort"])); err == nil {
			return u
		}
	}
	return nil
}

func (m *Manager) WebDistDir() string {
	if strings.TrimSpace(m.dataDir) == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "web-dist")
}

func (m *Manager) HasWebDistOverride() bool {
	webDir := m.WebDistDir()
	if webDir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(webDir, "index.html"))
	if err != nil || info.IsDir() {
		return false
	}
	// 仅当热更新缓存的前端版本严格高于当前二进制内嵌版本时才生效，防止重装新版 App 后仍被旧热更新缓存遮盖
	if version.Version != "" && version.Version != "dev" {
		data, readErr := os.ReadFile(filepath.Join(webDir, "version.json"))
		if readErr == nil {
			var meta frontendVersionMeta
			if jsonErr := json.Unmarshal(data, &meta); jsonErr == nil && strings.TrimSpace(meta.Version) != "" {
				if CompareSemver(meta.Version, version.Version) <= 0 {
					return false
				}
			}
		}
	}
	return true
}

func (m *Manager) CurrentFrontendVersion() string {
	if m.HasWebDistOverride() {
		webDir := m.WebDistDir()
		if data, err := os.ReadFile(filepath.Join(webDir, "version.json")); err == nil {
			var meta frontendVersionMeta
			if err := json.Unmarshal(data, &meta); err == nil && strings.TrimSpace(meta.Version) != "" {
				return strings.TrimSpace(meta.Version)
			}
		}
	}
	return version.Version
}

func (m *Manager) GetInfo() UpdateInfo {
	return UpdateInfo{
		Version:         version.Version,
		FrontendVersion: m.CurrentFrontendVersion(),
		Commit:          version.Commit,
		BuildTime:       version.BuildTime,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		Platform:        version.PlatformKey(),
		HasWebOverride:  m.HasWebDistOverride(),
		ManifestURL:     m.manifestURL,
		Repo:            version.Repo,
		DataDir:         m.dataDir,
		UpdateSupported: m.dataDir != "",
	}
}

func (m *Manager) FetchManifest(ctx context.Context) (*Manifest, error) {
	retryDelays := []time.Duration{350 * time.Millisecond, 800 * time.Millisecond}
	var lastErr error

	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, m.manifestURL, nil)
		if err != nil {
			cancel()
			return nil, err
		}
		req.Header.Set("User-Agent", "MultiServerMonitor/"+version.Version)
		req.Header.Set("Accept", "application/json")

		resp, err := m.httpClient.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if attempt < len(retryDelays) && isRetryableNetErr(err) {
				m.httpClient.CloseIdleConnections()
				invalidateSystemProxyCache()
				select {
				case <-time.After(retryDelays[attempt]):
					continue
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			break
		}

		if resp.StatusCode == http.StatusNotFound {
			_ = resp.Body.Close()
			cancel()
			return nil, errors.New("当前仓库尚未发布包含 manifest.json 的正式 Release，请等待发版流水线完成后再试")
		}
		if resp.StatusCode >= 500 && attempt < len(retryDelays) {
			lastErr = fmt.Errorf("更新清单接口返回异常状态码: %d", resp.StatusCode)
			_ = resp.Body.Close()
			cancel()
			m.httpClient.CloseIdleConnections()
			select {
			case <-time.After(retryDelays[attempt]):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			cancel()
			return nil, fmt.Errorf("更新清单接口返回异常状态码: %d", resp.StatusCode)
		}

		var manifest Manifest
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&manifest)
		_ = resp.Body.Close()
		cancel()
		if decErr != nil {
			lastErr = decErr
			if attempt < len(retryDelays) && isRetryableNetErr(decErr) {
				m.httpClient.CloseIdleConnections()
				invalidateSystemProxyCache()
				select {
				case <-time.After(retryDelays[attempt]):
					continue
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return nil, fmt.Errorf("解析更新清单失败: %w", decErr)
		}
		if strings.TrimSpace(manifest.Version) == "" {
			return nil, errors.New("更新清单缺少 version 字段")
		}
		if strings.TrimSpace(manifest.FrontendVersion) == "" {
			manifest.FrontendVersion = manifest.Version
		}
		return &manifest, nil
	}

	if errors.Is(lastErr, context.DeadlineExceeded) || strings.Contains(lastErr.Error(), "Timeout") {
		return nil, fmt.Errorf("连接 GitHub Releases 超时（请确认已开启代理或网络畅通）: %w", lastErr)
	}
	if isRetryableNetErr(lastErr) && strings.Contains(strings.ToLower(lastErr.Error()), "eof") {
		return nil, fmt.Errorf("获取更新清单失败：代理或网络连接被远端中断 (EOF)，请点击重试或检查代理节点 (%w)", lastErr)
	}
	return nil, fmt.Errorf("获取更新清单失败: %w", lastErr)
}

func (m *Manager) CheckUpdate(ctx context.Context) (*CheckResult, error) {
	manifest, err := m.FetchManifest(ctx)
	if err != nil {
		return nil, err
	}

	platform := version.PlatformKey()
	currCore := version.Version
	currFrontend := m.CurrentFrontendVersion()

	res := &CheckResult{
		CurrentVersion:         currCore,
		CurrentFrontendVersion: currFrontend,
		LatestVersion:          manifest.Version,
		LatestFrontendVersion:  manifest.FrontendVersion,
		ReleaseNotes:           manifest.ReleaseNotes,
		RecentReleases:         manifest.RecentReleases,
		PublishedAt:            manifest.PublishedAt,
		Platform:               platform,
	}

	if asset, ok := manifest.Assets[platform]; ok && asset.URL != "" {
		assetCopy := asset
		res.CoreAsset = &assetCopy
		res.HasCoreUpdate = CompareSemver(manifest.Version, currCore) > 0
	}
	if asset, ok := manifest.Assets["frontend"]; ok && asset.URL != "" {
		assetCopy := asset
		res.FrontendAsset = &assetCopy
		res.HasFrontendUpdate = CompareSemver(manifest.FrontendVersion, currFrontend) > 0
	}
	return res, nil
}

func (m *Manager) ApplyFrontendUpdate(ctx context.Context) (*ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(m.dataDir) == "" {
		return nil, errors.New("未配置 dataDir，无法写入前端热更新目录")
	}

	manifest, err := m.FetchManifest(ctx)
	if err != nil {
		return nil, err
	}
	return m.applyFrontendLocked(ctx, manifest)
}

func (m *Manager) applyFrontendLocked(ctx context.Context, manifest *Manifest) (*ApplyResult, error) {
	if strings.TrimSpace(m.dataDir) == "" {
		return nil, errors.New("未配置 dataDir，无法写入前端热更新目录")
	}

	asset, ok := manifest.Assets["frontend"]
	if !ok || strings.TrimSpace(asset.URL) == "" {
		return nil, errors.New("当前版本未提供前端热更新包")
	}

	if err := os.MkdirAll(m.dataDir, 0755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	tmpArchive, err := os.CreateTemp(m.dataDir, "frontend-update-*.tar.gz")
	if err != nil {
		return nil, err
	}
	tmpArchivePath := tmpArchive.Name()
	defer os.Remove(tmpArchivePath)

	if err := m.downloadFileAndVerify(ctx, asset.URL, asset.SHA256, tmpArchive); err != nil {
		_ = tmpArchive.Close()
		return nil, err
	}
	if err := tmpArchive.Close(); err != nil {
		return nil, err
	}

	stagingDir := filepath.Join(m.dataDir, fmt.Sprintf("web-dist.staging-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return nil, err
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	if err := extractTarGzSafe(tmpArchivePath, stagingDir); err != nil {
		return nil, fmt.Errorf("解压前端热更新包失败: %w", err)
	}

	if info, err := os.Stat(filepath.Join(stagingDir, "index.html")); err != nil || info.IsDir() {
		return nil, errors.New("前端热更新包校验失败：缺少入口 index.html")
	}

	metaBytes, _ := json.MarshalIndent(frontendVersionMeta{
		Version:   manifest.FrontendVersion,
		UpdatedAt: time.Now().Format(time.RFC3339),
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(stagingDir, "version.json"), metaBytes, 0644); err != nil {
		return nil, err
	}

	targetDir := m.WebDistDir()
	backupDir := filepath.Join(m.dataDir, fmt.Sprintf("web-dist.bak-%d", time.Now().UnixNano()))
	hasOld := false
	if _, err := os.Stat(targetDir); err == nil {
		if err := os.Rename(targetDir, backupDir); err != nil {
			return nil, fmt.Errorf("切换旧前端目录失败: %w", err)
		}
		hasOld = true
	}

	if err := os.Rename(stagingDir, targetDir); err != nil {
		if hasOld {
			_ = os.Rename(backupDir, targetDir)
		}
		return nil, fmt.Errorf("激活新前端目录失败: %w", err)
	}
	cleanupStaging = false
	if hasOld {
		_ = os.RemoveAll(backupDir)
	}

	return &ApplyResult{
		Target:          "frontend",
		NewVersion:      manifest.FrontendVersion,
		RestartRequired: false,
		Message:         fmt.Sprintf("前端界面已热更新至 v%s，刷新页面立即生效", strings.TrimPrefix(manifest.FrontendVersion, "v")),
	}, nil
}

func (m *Manager) ApplyCoreUpdate(ctx context.Context) (*ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(m.execPath) == "" {
		return nil, errors.New("无法定位当前核心可执行文件路径")
	}

	manifest, err := m.FetchManifest(ctx)
	if err != nil {
		return nil, err
	}
	return m.applyCoreLocked(ctx, manifest)
}

func (m *Manager) applyCoreLocked(ctx context.Context, manifest *Manifest) (*ApplyResult, error) {
	if strings.TrimSpace(m.execPath) == "" {
		return nil, errors.New("无法定位当前核心可执行文件路径")
	}

	platform := version.PlatformKey()
	asset, ok := manifest.Assets[platform]
	if !ok || strings.TrimSpace(asset.URL) == "" {
		return nil, fmt.Errorf("当前 Release 未提供平台 [%s] 的核心更新文件", platform)
	}

	newPath := m.execPath + ".new"
	tmpPath := m.execPath + ".downloading"
	_ = os.Remove(tmpPath)

	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return nil, fmt.Errorf("创建核心更新临时文件失败: %w", err)
	}

	if err := m.downloadFileAndVerify(ctx, asset.URL, asset.SHA256, outFile); err != nil {
		_ = outFile.Close()
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	_ = os.Remove(newPath)
	if err := os.Rename(tmpPath, newPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("落盘核心更新文件失败: %w", err)
	}

	// 新版核心已内嵌最新前端：清理不高于新核心版本的旧 web-dist 覆盖目录，避免遮蔽或残留冗余目录
	if webDir := m.WebDistDir(); webDir != "" {
		if _, statErr := os.Stat(webDir); statErr == nil {
			shouldRemove := true
			if data, readErr := os.ReadFile(filepath.Join(webDir, "version.json")); readErr == nil {
				var meta frontendVersionMeta
				if jsonErr := json.Unmarshal(data, &meta); jsonErr == nil && strings.TrimSpace(meta.Version) != "" {
					if CompareSemver(meta.Version, manifest.Version) > 0 {
						shouldRemove = false
					}
				}
			}
			if shouldRemove {
				_ = os.RemoveAll(webDir)
			}
		}
	}

	if m.onRequestRestart != nil {
		go func() {
			time.Sleep(350 * time.Millisecond)
			m.onRequestRestart()
		}()
	}

	return &ApplyResult{
		Target:          "core",
		NewVersion:      manifest.Version,
		RestartRequired: true,
		Message:         fmt.Sprintf("核心引擎 v%s 校验完成，正在自动重启生效...", strings.TrimPrefix(manifest.Version, "v")),
	}, nil
}

// ApplyFullUpdate 智能一键升级：自动判断核心与前端版本，避免用户点击两次
func (m *Manager) ApplyFullUpdate(ctx context.Context) (*ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	manifest, err := m.FetchManifest(ctx)
	if err != nil {
		return nil, err
	}

	platform := version.PlatformKey()
	_, hasCoreAsset := manifest.Assets[platform]
	needCore := hasCoreAsset && strings.TrimSpace(manifest.Assets[platform].URL) != "" &&
		CompareSemver(manifest.Version, version.Version) > 0

	_, hasFrontendAsset := manifest.Assets["frontend"]
	needFrontend := hasFrontendAsset && strings.TrimSpace(manifest.Assets["frontend"].URL) != "" &&
		CompareSemver(manifest.FrontendVersion, m.CurrentFrontendVersion()) > 0

	if !needCore && !needFrontend {
		return &ApplyResult{
			Target:          "all",
			NewVersion:      version.Version,
			RestartRequired: false,
			Message:         "当前已是最新版本，无需更新",
		}, nil
	}

	if needCore {
		// 仅当纯前端版本严格高于新核心内嵌版本时才额外写入 web-dist 补丁
		if needFrontend && CompareSemver(manifest.FrontendVersion, manifest.Version) > 0 {
			if _, err := m.applyFrontendLocked(ctx, manifest); err != nil {
				return nil, err
			}
		}
		res, err := m.applyCoreLocked(ctx, manifest)
		if err != nil {
			return nil, err
		}
		res.Target = "all"
		res.Message = fmt.Sprintf("核心引擎与前端界面 v%s 校验完成，正在自动热重启生效...", strings.TrimPrefix(manifest.Version, "v"))
		return res, nil
	}

	return m.applyFrontendLocked(ctx, manifest)
}

func (m *Manager) RollbackFrontend() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	webDir := m.WebDistDir()
	if webDir == "" {
		return errors.New("未配置数据目录")
	}
	if err := os.RemoveAll(webDir); err != nil {
		return fmt.Errorf("回退内置前端失败: %w", err)
	}
	return nil
}

func (m *Manager) downloadFileAndVerify(ctx context.Context, downloadURL, expectedSHA256 string, dst *os.File) error {
	retryDelays := []time.Duration{400 * time.Millisecond, 900 * time.Millisecond}
	var lastErr error

	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt > 0 {
			if _, seekErr := dst.Seek(0, io.SeekStart); seekErr != nil {
				return seekErr
			}
			if truncErr := dst.Truncate(0); truncErr != nil {
				return truncErr
			}
		}

		err := m.downloadAndVerify(ctx, downloadURL, expectedSHA256, dst)
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt < len(retryDelays) && isRetryableNetErr(err) {
			m.httpClient.CloseIdleConnections()
			invalidateSystemProxyCache()
			select {
			case <-time.After(retryDelays[attempt]):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		break
	}
	return lastErr
}

func (m *Manager) downloadAndVerify(ctx context.Context, url, expectedSHA256 string, dst io.Writer) error {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MultiServerMonitor/"+version.Version)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新资源失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载更新资源返回异常状态码: %d", resp.StatusCode)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, hasher), resp.Body); err != nil {
		return fmt.Errorf("写入更新文件失败: %w", err)
	}

	if expected := strings.ToLower(strings.TrimSpace(expectedSHA256)); expected != "" {
		actual := hex.EncodeToString(hasher.Sum(nil))
		if actual != expected {
			return fmt.Errorf("SHA256 校验失败: expect %s, got %s", expected, actual)
		}
	}
	return nil
}

func extractTarGzSafe(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}

		name := strings.TrimPrefix(hdr.Name, "./")
		if name == "" || name == "." {
			continue
		}
		targetPath := filepath.Join(destDir, filepath.FromSlash(name))
		cleanTarget := filepath.Clean(targetPath)
		if cleanTarget != filepath.Clean(destDir) && !strings.HasPrefix(cleanTarget, cleanDest) {
			return fmt.Errorf("检测到非法压缩路径穿越: %s", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(cleanTarget, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(cleanTarget), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, 64*1024*1024)); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
	return nil
}

// CompareSemver 比较语义化版本号：a > b 返回 1，a < b 返回 -1，相等返回 0
func CompareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	var parts [3]int
	clean := strings.TrimSpace(v)
	clean = strings.TrimPrefix(clean, "v")
	clean = strings.TrimPrefix(clean, "V")
	if idx := strings.IndexAny(clean, "-+"); idx != -1 {
		clean = clean[:idx]
	}
	segs := strings.Split(clean, ".")
	for i := 0; i < 3 && i < len(segs); i++ {
		n, err := strconv.Atoi(segs[i])
		if err == nil && n >= 0 {
			parts[i] = n
		}
	}
	return parts
}
