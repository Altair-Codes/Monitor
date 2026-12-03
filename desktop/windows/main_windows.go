//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"github.com/jchv/go-webview2"
)

const (
	windowTitleMain          = "Multi-Server Monitor"
	targetPort               = 28800
	exitCodeRestartForUpdate = 42
)

type coreRunner struct {
	mu                sync.Mutex
	cmd               *exec.Cmd
	logFile           *os.File
	dataDir           string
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
	cmd := exec.Command(coreExe,
		"-mode=standalone",
		fmt.Sprintf("-port=%d", targetPort),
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
	log.Printf("monitor-core.exe 已启动 (PID: %d, Port: %d)", cmd.Process.Pid, targetPort)
	r.mu.Unlock()

	go r.watchProcess(cmd)
	return nil
}

func (r *coreRunner) watchProcess(cmd *exec.Cmd) {
	err := cmd.Wait()

	r.mu.Lock()
	if r.cmd == cmd {
		r.cmd = nil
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
		r.mu.Unlock()
		log.Println("检测到核心热更新重启信号 (exit 42)，正在无感拉起新版本...")
		if startErr := r.start(); startErr != nil {
			log.Printf("热更新拉起失败: %v", startErr)
		} else if onUpdated != nil {
			go func() {
				waitForBackendHealth(targetPort, 6*time.Second)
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
	if lf != nil {
		_ = lf.Close()
	}
}

func waitForBackendHealth(port int, timeout time.Duration) {
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", port)
	client := &http.Client{Timeout: 500 * time.Millisecond}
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
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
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

	var activeWebViewMu sync.Mutex
	var activeWebView webview2.WebView
	targetURL := fmt.Sprintf("http://127.0.0.1:%d", targetPort)

	runner := &coreRunner{
		dataDir: dataDir,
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

	err := openDesktopWindow(targetURL, func(wv webview2.WebView) {
		activeWebViewMu.Lock()
		activeWebView = wv
		activeWebViewMu.Unlock()

		waitForBackendHealth(targetPort, 8*time.Second)
		wv.Dispatch(func() {
			wv.Navigate(targetURL)
		})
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
