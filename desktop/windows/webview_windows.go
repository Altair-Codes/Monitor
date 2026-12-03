//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
)

func openDesktopWindow(url string, onReady func(), onBeforeQuit func()) error {
	webviewDataPath := filepath.Join(resolveDataDir(), "webview2")
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  webviewDataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  "Multi-Server Monitor",
			Width:  1240,
			Height: 800,
			Center: true,
		},
	})
	if w == nil {
		return launchEdgeAppFallback(url, onReady, onBeforeQuit)
	}
	defer w.Destroy()

	w.SetSize(1240, 800, webview2.HintNone)
	w.SetSize(980, 640, webview2.HintMin)
	w.Navigate(url)

	if onReady != nil {
		go onReady()
	}

	w.Run()
	if onBeforeQuit != nil {
		onBeforeQuit()
	}
	return nil
}

func launchEdgeAppFallback(url string, onReady func(), onBeforeQuit func()) error {
	edgePaths := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	var edgeExe string
	for _, p := range edgePaths {
		if fileExists(p) {
			edgeExe = p
			break
		}
	}
	if edgeExe == "" {
		if found, err := exec.LookPath("msedge.exe"); err == nil {
			edgeExe = found
		}
	}
	if edgeExe == "" {
		return fmt.Errorf("未检测到 WebView2 Runtime 或 Microsoft Edge，请访问浏览器: %s", url)
	}

	userDataDir := filepath.Join(resolveDataDir(), "edge-profile")
	cmd := exec.Command(edgeExe,
		"--app="+url,
		"--user-data-dir="+userDataDir,
		"--window-size=1240,800",
		"--no-first-run",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	if onReady != nil {
		go onReady()
	}
	_ = cmd.Wait()
	time.Sleep(150 * time.Millisecond)
	if onBeforeQuit != nil {
		onBeforeQuit()
	}
	return nil
}
