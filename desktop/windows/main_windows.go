//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
)

const (
	windowTitleMain          = "Multi-Server Monitor"
	defaultPort              = 28800
	exitCodeRestartForUpdate = 42
)

// shellVersion 构建时通过 -ldflags "-X main.shellVersion=x.y.z" 注入
var shellVersion = "dev"

type coreRunner struct {
	mu                sync.Mutex
	cmd               *exec.Cmd
	logFile           *os.File
	dataDir           string
	port              int
	terminating       bool
	restartTimestamps []time.Time
	onCoreUpdated     func()
}

func resolveDataDir() string {
	appData, err := os.UserConfigDir()
	if err != nil || appData == "" {
		home, _ := os.UserHomeDir()
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	dir := filepath.Join(appData, "MultiServerMonitor")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func prepareCoreExecutable(dataDir string) (string, error) {
	binDir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return "", err
	}

	runtimeCore := filepath.Join(binDir, "monitor-core.exe")
	pendingNew := filepath.Join(binDir, "monitor-core.exe.new")
	seedMarker := filepath.Join(binDir, ".bundle-seed")

	// 1. 若存在自更新落盘的新二进制，优先原子替换
	if fileExists(pendingNew) {
		backup := filepath.Join(binDir, "monitor-core.exe.bak")
		_ = os.Remove(backup)
		if fileExists(runtimeCore) {
			_ = os.Rename(runtimeCore, backup)
		}
		if err := os.Rename(pendingNew, runtimeCore); err != nil {
			log.Printf("热更新替换 monitor-core.exe 失败: %v", err)
			if fileExists(backup) {
				_ = os.Rename(backup, runtimeCore)
			}
		} else {
			_ = os.Remove(backup)
			log.Println("已完成 monitor-core.exe 热更新原子替换")
		}
	}

	// 2. 与安装目录下的种子 monitor-core.exe 对比签名，若首次或安装包升级则同步
	exePath, err := os.Executable()
	if err == nil {
		seedCore := filepath.Join(filepath.Dir(exePath), "monitor-core.exe")
		if fileExists(seedCore) {
			if info, statErr := os.Stat(seedCore); statErr == nil {
				sig := fmt.Sprintf("%d-%d", info.Size(), info.ModTime().Unix())
				savedSigBytes, _ := os.ReadFile(seedMarker)
				if !fileExists(runtimeCore) || string(savedSigBytes) != sig {
					if copyErr := copyFileAtomic(seedCore, runtimeCore); copyErr != nil {
						log.Printf("同步 monitor-core.exe 种子失败: %v", copyErr)
						if !fileExists(runtimeCore) {
							return seedCore, nil
						}
					} else {
						_ = os.WriteFile(seedMarker, []byte(sig), 0644)
						log.Println("已同步 monitor-core.exe 种子至运行目录")
					}
				}
			}
		}
	}

	if !fileExists(runtimeCore) {
		return "", errors.New("未找到 monitor-core.exe，请确认同目录或运行目录包含核心二进制")
	}
	return runtimeCore, nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".seed.tmp"
	_ = os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(dst)
	return os.Rename(tmp, dst)
}

func (r *coreRunner) openLogFile() *os.File {
	logPath := filepath.Join(r.dataDir, "monitor-core.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() > 5*1024*1024 {
		_ = os.WriteFile(logPath, nil, 0644)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil
	}
	return f
}

func (r *coreRunner) start() error {
	r.mu.Lock()
	if r.terminating {
		r.mu.Unlock()
		return nil
	}

	coreExe, err := prepareCoreExecutable(r.dataDir)
	if err != nil {
		r.mu.Unlock()
		return err
	}

	configPath := filepath.Join(r.dataDir, "servers.json")
	listenPort := r.port
	if listenPort <= 0 {
		listenPort = defaultPort
	}
	cmd := exec.Command(coreExe,
		"-mode=standalone",
		fmt.Sprintf("-port=%d", listenPort),
		"-config="+configPath,
		"-data-dir="+r.dataDir,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW，彻底避免弹出控制台黑窗
	}

	if r.logFile != nil {
		_ = r.logFile.Close()
		r.logFile = nil
	}
	if lf := r.openLogFile(); lf != nil {
		r.logFile = lf
		cmd.Stdout = lf
		cmd.Stderr = lf
	}

	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		return err
	}
	r.cmd = cmd
	setWindowsCorePID(cmd.Process.Pid)
	log.Printf("monitor-core.exe 已启动 (PID: %d, Port: %d)", cmd.Process.Pid, listenPort)
	r.mu.Unlock()

	go r.watchProcess(cmd)
	return nil
}

func (r *coreRunner) watchProcess(cmd *exec.Cmd) {
	err := cmd.Wait()

	r.mu.Lock()
	if r.cmd == cmd {
		r.cmd = nil
		setWindowsCorePID(0)
	}
	if r.terminating {
		r.mu.Unlock()
		return
	}

	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
	}

	if exitCode == exitCodeRestartForUpdate {
		onUpdated := r.onCoreUpdated
		listenPort := r.port
		if listenPort <= 0 {
			listenPort = defaultPort
		}
		r.mu.Unlock()
		log.Println("检测到核心热更新重启信号 (exit 42)，正在无感拉起新版本...")
		if startErr := r.start(); startErr != nil {
			log.Printf("热更新拉起失败: %v", startErr)
		} else if onUpdated != nil {
			go func() {
				waitForBackendHealth(listenPort, 6*time.Second)
				onUpdated()
			}()
		}
		return
	}

	now := time.Now()
	filtered := r.restartTimestamps[:0]
	for _, ts := range r.restartTimestamps {
		if now.Sub(ts) < 60*time.Second {
			filtered = append(filtered, ts)
		}
	}
	if len(filtered) >= 5 {
		r.restartTimestamps = filtered
		r.mu.Unlock()
		log.Println("60 秒内重启次数已达上限 (5次)，暂停自动重启")
		return
	}
	r.restartTimestamps = append(filtered, now)
	r.mu.Unlock()

	log.Printf("monitor-core.exe 异常退出 (code: %d, err: %v)，1 秒后自动拉起...", exitCode, err)
	time.Sleep(1 * time.Second)
	if startErr := r.start(); startErr != nil {
		log.Printf("自动拉起失败: %v", startErr)
	}
}

func (r *coreRunner) stop() {
	r.mu.Lock()
	r.terminating = true
	cmd := r.cmd
	r.cmd = nil
	lf := r.logFile
	r.logFile = nil
	r.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	setWindowsCorePID(0)
	if lf != nil {
		_ = lf.Close()
	}
}

func pickAvailablePort(preferred int) int {
	for p := preferred; p <= preferred+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			_ = ln.Close()
			return p
		}
	}
	return preferred
}

func waitForBackendHealth(port int, timeout time.Duration) bool {
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", port)
	client := &http.Client{
		Timeout:   500 * time.Millisecond,
		Transport: &http.Transport{Proxy: nil},
	}
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		resp, err := client.Get(healthURL)
		if err == nil {
			var payload struct {
				Status string `json:"status"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&payload)
			_ = resp.Body.Close()
			if payload.Status == "ok" {
				return true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func readLogTail(logPath string, maxBytes int) string {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "暂无核心服务日志"
	}
	if len(data) > maxBytes {
		data = data[len(data)-maxBytes:]
	}
	return strings.TrimSpace(string(data))
}

func buildStartupErrorHTML(port int, logTail string) string {
	escapedLog := html.EscapeString(logTail)
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<style>
  body { margin:0; padding:36px; background:#f5f5f7; color:#1d1d1f; font-family:"Microsoft YaHei UI","Segoe UI",sans-serif; }
  .card { max-width:740px; margin:24px auto; background:#ffffff; border:1px solid rgba(0,0,0,0.08); border-radius:14px; padding:26px 28px; box-shadow:0 4px 18px rgba(0,0,0,0.05); }
  h2 { margin:0 0 10px; font-size:18px; color:#cf222e; }
  p { margin:0 0 14px; font-size:13.5px; color:#48484a; line-height:1.6; }
  pre { background:#1d1d1f; color:#f5f5f7; padding:12px 14px; border-radius:8px; font-size:12px; line-height:1.5; max-height:280px; overflow:auto; white-space:pre-wrap; word-break:break-all; }
  button { margin-top:14px; padding:8px 16px; border:none; border-radius:8px; background:#0071e3; color:#fff; font-size:13px; font-weight:600; cursor:pointer; }
</style>
</head>
<body>
  <div class="card">
    <h2>本地核心引擎启动超时或异常（端口 %d）</h2>
    <p>可能原因：此前误打开的旧版后台进程占用了资源，或本机安全软件拦截了 monitor-core.exe。您可点击下方重试连接，或完全退出后重新启动。</p>
    <pre>%s</pre>
    <button onclick="location.href='http://127.0.0.1:%d/'">重试连接工作台</button>
  </div>
</body>
</html>`, port, escapedLog, port)
}

func main() {
	enableHighDPI()

	mutexHandle, ok := ensureSingleInstance(windowTitleMain)
	if !ok {
		return
	}
	defer releaseMutex(mutexHandle)

	dataDir := resolveDataDir()
	shellLogPath := filepath.Join(dataDir, "monitor-shell.log")
	if lf, err := os.OpenFile(shellLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
		log.SetOutput(lf)
		defer lf.Close()
	}

	listenPort := pickAvailablePort(defaultPort)
	targetURL := fmt.Sprintf("http://127.0.0.1:%d", listenPort)

	var activeWebViewMu sync.Mutex
	var activeWebView webview2.WebView

	runner := &coreRunner{
		dataDir: dataDir,
		port:    listenPort,
		onCoreUpdated: func() {
			activeWebViewMu.Lock()
			wv := activeWebView
			activeWebViewMu.Unlock()
			if wv != nil {
				wv.Dispatch(func() {
					wv.Navigate(targetURL)
				})
			}
		},
	}
	if err := runner.start(); err != nil {
		log.Printf("启动 monitor-core.exe 失败: %v", err)
		showErrorDialog("Multi-Server Monitor 启动失败", fmt.Sprintf("无法启动本地核心服务：%v\n请尝试重新安装应用程序。", err))
		return
	}
	defer runner.stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		runner.stop()
		os.Exit(0)
	}()

	// 主线程短暂等待核心就绪（通常 <150ms），避免窗口消息循环前 Dispatch 竞态
	initialReady := waitForBackendHealth(listenPort, 2500*time.Millisecond)

	err := openDesktopWindow(targetURL, initialReady, listenPort, func(wv webview2.WebView) {
		activeWebViewMu.Lock()
		activeWebView = wv
		activeWebViewMu.Unlock()

		if initialReady {
			return
		}
		// 延迟 200ms 确保已进入 w.Run() 消息循环后再 Dispatch，避免 WM_APP 丢失
		time.Sleep(200 * time.Millisecond)
		if waitForBackendHealth(listenPort, 10*time.Second) {
			wv.Dispatch(func() {
				wv.Navigate(targetURL)
			})
		} else {
			errHTML := buildStartupErrorHTML(listenPort, readLogTail(filepath.Join(dataDir, "monitor-core.log"), 3072))
			wv.Dispatch(func() {
				wv.SetHtml(errHTML)
			})
		}
	}, func() {
		activeWebViewMu.Lock()
		activeWebView = nil
		activeWebViewMu.Unlock()
		runner.stop()
	})
	if err != nil {
		log.Printf("打开桌面窗口失败: %v", err)
		showErrorDialog("Multi-Server Monitor 窗口初始化失败", fmt.Sprintf("无法打开原生程序窗口：%v\n\n请确认系统已安装 Microsoft Edge WebView2 运行时。", err))
	}
}
