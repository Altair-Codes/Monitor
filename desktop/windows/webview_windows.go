//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jchv/go-webview2"
)

func buildDesktopSplashHTML(initialDark bool) string {
	htmlClass := ""
	if initialDark {
		htmlClass = ` class="dark"`
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN"%s>
<head>`, htmlClass) + `
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    height: 100%;
    width: 100%;
    background: #f5f5f7;
    color: #1d1d1f;
    font-family: "Microsoft YaHei UI", "Segoe UI", -apple-system, BlinkMacSystemFont, sans-serif;
    display: flex;
    align-items: center;
    justify-content: center;
    user-select: none;
    overflow: hidden;
  }
  .splash-card {
    background: #ffffff;
    border: 1px solid rgba(0, 0, 0, 0.08);
    border-radius: 16px;
    padding: 36px 46px;
    text-align: center;
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.06);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
    min-width: 340px;
  }
  .logo-badge {
    width: 48px;
    height: 48px;
    border-radius: 12px;
    background: #0071e3;
    color: #ffffff;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .title {
    font-size: 17px;
    font-weight: 600;
    letter-spacing: -0.01em;
  }
  .subtitle {
    font-size: 13px;
    color: #6e6e73;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .spinner {
    width: 14px;
    height: 14px;
    border: 2px solid rgba(0, 113, 227, 0.2);
    border-top-color: #0071e3;
    border-radius: 50%;
    animation: spin 0.75s linear infinite;
  }
  @keyframes spin {
    to { transform: rotate(360deg); }
  }
  html.dark, html.dark body {
    background: #0f1116;
    color: #f1f5f9;
  }
  html.dark .splash-card {
    background: #181b22;
    border-color: rgba(255, 255, 255, 0.09);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.42);
  }
  html.dark .logo-badge {
    background: #3b82f6;
  }
  html.dark .subtitle {
    color: #94a3b8;
  }
  @media (prefers-color-scheme: dark) {
    html, body {
      background: #0f1116;
      color: #f1f5f9;
    }
    .splash-card {
      background: #181b22;
      border-color: rgba(255, 255, 255, 0.09);
      box-shadow: 0 12px 32px rgba(0, 0, 0, 0.42);
    }
    .logo-badge {
      background: #3b82f6;
    }
    .subtitle {
      color: #94a3b8;
    }
  }
</style>
</head>
<body>
  <div class="splash-card">
    <div class="logo-badge">
      <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
        <rect x="2" y="3" width="20" height="7" rx="2" />
        <rect x="2" y="14" width="20" height="7" rx="2" />
        <line x1="6" y1="6.5" x2="6.01" y2="6.5" />
        <line x1="6" y1="17.5" x2="6.01" y2="17.5" />
      </svg>
    </div>
    <div class="title">Multi-Server Monitor</div>
    <div class="subtitle">
      <span class="spinner"></span>
      <span>正在初始化本地监控引擎与图形工作台...</span>
    </div>
  </div>
</body>
</html>`
}

const windowsDesktopInitScriptTemplate = `
(function() {
  var pending = new Map();
  var seq = 1;
  window.__monitorWinMaximized = false;
  window.__monitorSetWindowMaximized = function(maxFlag) {
    var next = Boolean(maxFlag);
    window.__monitorWinMaximized = next;
    try {
      window.dispatchEvent(new CustomEvent('monitor-window-state', { detail: { maximized: next } }));
    } catch (e) {}
  };
  window.__monitorResolveNative = function(reqId, ok, rawJson) {
    var entry = pending.get(reqId);
    if (!entry) return;
    pending.delete(reqId);
    try {
      var parsed = rawJson ? JSON.parse(rawJson) : null;
      if (ok) entry.resolve(parsed);
      else entry.reject(new Error((parsed && parsed.error) ? parsed.error : String(parsed || '原生操作失败')));
    } catch (e) {
      if (ok) entry.resolve(rawJson);
      else entry.reject(new Error(String(rawJson || e)));
    }
  };
  function invokeNative(action, payload) {
    return new Promise(function(resolve, reject) {
      if (typeof window.__monitorWinNativeInvoke !== 'function') {
        reject(new Error('Windows 原生桥接尚未初始化'));
        return;
      }
      var reqId = 'win_' + (seq++);
      pending.set(reqId, { resolve: resolve, reject: reject });
      window.__monitorWinNativeInvoke(reqId, action, JSON.stringify(payload || {}));
    });
  }
  window.__MONITOR_DESKTOP__ = {
    platform: 'windows',
    shellVersion: __SHELL_VERSION__,
    hasNativeDialog: true,
    hasCustomTitlebar: true,
    pickSavePath: function(opts) { return invokeNative('pickSavePath', opts || {}); },
    pickDirectory: function(opts) { return invokeNative('pickDirectory', opts || {}); },
    revealInFinder: function(path) { return invokeNative('revealInFinder', { path: path || '' }); },
    setAppearance: function(mode, resolved) { return invokeNative('setAppearance', { mode: mode || 'system', resolved: resolved || '' }); },
    getMemoryStats: function() { return invokeNative('getMemoryStats', {}); },
    trimMemory: function() { return invokeNative('trimMemory', {}); },
    startDrag: function() { return invokeNative('startDrag', {}); },
    startResize: function(hitTest) { return invokeNative('startResize', { hitTest: hitTest || 0 }); },
    minimizeWindow: function() { return invokeNative('minimizeWindow', {}); },
    toggleMaximize: function() { return invokeNative('toggleMaximize', {}); },
    closeWindow: function() { return invokeNative('closeWindow', {}); },
    getWindowState: function() { return invokeNative('getWindowState', {}); },
    readClipboardText: function() { return invokeNative('readClipboardText', {}); },
    writeClipboardText: function(text) { return invokeNative('writeClipboardText', { text: String(text || '') }); }
  };
})();
if (document.documentElement) {
  document.documentElement.dataset.platform = 'windows';
  document.documentElement.dataset.customTitlebar = 'true';
}
(function() {
  var EDGE = 6;
  function detectResizeHit(e) {
    if (window.__monitorWinMaximized) return null;
    var target = e.target;
    if (target && target.closest && target.closest('.win-titlebar-controls')) return null;
    var w = window.innerWidth || 0;
    var h = window.innerHeight || 0;
    var x = e.clientX;
    var y = e.clientY;
    var left = x <= EDGE;
    var right = x >= w - EDGE;
    var top = y <= EDGE;
    var bottom = y >= h - EDGE;
    if (top && left) return { ht: 13, cursor: 'nwse-resize' };
    if (top && right) return { ht: 14, cursor: 'nesw-resize' };
    if (bottom && left) return { ht: 16, cursor: 'nesw-resize' };
    if (bottom && right) return { ht: 17, cursor: 'nwse-resize' };
    if (left) return { ht: 10, cursor: 'ew-resize' };
    if (right) return { ht: 11, cursor: 'ew-resize' };
    if (top) return { ht: 12, cursor: 'ns-resize' };
    if (bottom) return { ht: 15, cursor: 'ns-resize' };
    return null;
  }
  var lastCursor = '';
  document.addEventListener('mousemove', function(e) {
    var hit = detectResizeHit(e);
    var next = hit ? hit.cursor : '';
    if (next !== lastCursor && document.documentElement) {
      document.documentElement.style.cursor = next;
      lastCursor = next;
    }
  }, true);
  document.addEventListener('mousedown', function(e) {
    if (e.button !== 0) return;
    var hit = detectResizeHit(e);
    if (!hit) return;
    e.preventDefault();
    e.stopPropagation();
    if (window.__MONITOR_DESKTOP__ && typeof window.__MONITOR_DESKTOP__.startResize === 'function') {
      window.__MONITOR_DESKTOP__.startResize(hit.ht);
    }
  }, true);
})();
document.addEventListener('contextmenu', function (e) {
  var target = e.target;
  if (!target) {
    e.preventDefault();
    return;
  }
  if (target.closest && target.closest('input, textarea, pre, code, .xterm, .el-table')) {
    return;
  }
  var sel = window.getSelection ? window.getSelection().toString() : '';
  if (sel && sel.length > 0) {
    return;
  }
  e.preventDefault();
});
`

func buildWindowsDesktopInitScript() string {
	verJSON, _ := json.Marshal(strings.TrimPrefix(strings.TrimSpace(shellVersion), "v"))
	return strings.ReplaceAll(windowsDesktopInitScriptTemplate, "__SHELL_VERSION__", string(verJSON))
}

type winNativeInvokePayload struct {
	SuggestedName string `json:"suggestedName"`
	InitialDir    string `json:"initialDir"`
	Prompt        string `json:"prompt"`
	Path          string `json:"path"`
	Mode          string `json:"mode"`
	Resolved      string `json:"resolved"`
	HitTest       int    `json:"hitTest"`
	Text          string `json:"text"`
}

func bindWindowsNativeBridge(w webview2.WebView, dataDir string) {
	hwnd := uintptr(w.Window())
	_ = w.Bind("__monitorWinNativeInvoke", func(reqID string, action string, payloadJSON string) {
		var payload winNativeInvokePayload
		_ = json.Unmarshal([]byte(payloadJSON), &payload)

		// 窗口视觉属性与原生拖放/缩放/最小化/关闭直接调度至 Win32 UI 线程执行
		switch action {
		case "setAppearance":
			dark := resolveWindowsDarkMode(payload.Mode, payload.Resolved)
			saveWindowsAppearance(dataDir, payload.Mode, payload.Resolved, dark)
			dataBytes, _ := json.Marshal(map[string]any{"ok": true, "dark": dark})
			reqArg, _ := json.Marshal(reqID)
			payloadArg, _ := json.Marshal(string(dataBytes))
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, true, %s);", string(reqArg), string(payloadArg))
			w.Dispatch(func() {
				applyNativeWindowAppearance(hwnd, dark)
				w.Eval(script)
			})
			return
		case "startDrag":
			reqArg, _ := json.Marshal(reqID)
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, true, '{\"ok\":true}');", string(reqArg))
			w.Dispatch(func() {
				startNativeWindowDrag(hwnd)
				w.Eval(script)
			})
			return
		case "startResize":
			hitTest := payload.HitTest
			reqArg, _ := json.Marshal(reqID)
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, true, '{\"ok\":true}');", string(reqArg))
			w.Dispatch(func() {
				startNativeWindowResize(hwnd, hitTest)
				w.Eval(script)
			})
			return
		case "minimizeWindow":
			reqArg, _ := json.Marshal(reqID)
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, true, '{\"ok\":true}');", string(reqArg))
			w.Dispatch(func() {
				minimizeNativeWindow(hwnd)
				w.Eval(script)
			})
			return
		case "toggleMaximize":
			reqArg, _ := json.Marshal(reqID)
			w.Dispatch(func() {
				maxNow := toggleMaximizeNativeWindow(hwnd)
				dataBytes, _ := json.Marshal(map[string]any{"ok": true, "maximized": maxNow})
				payloadArg, _ := json.Marshal(string(dataBytes))
				script := fmt.Sprintf("window.__monitorSetWindowMaximized && window.__monitorSetWindowMaximized(%t); window.__monitorResolveNative && window.__monitorResolveNative(%s, true, %s);", maxNow, string(reqArg), string(payloadArg))
				w.Eval(script)
			})
			return
		case "closeWindow":
			reqArg, _ := json.Marshal(reqID)
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, true, '{\"ok\":true}');", string(reqArg))
			w.Dispatch(func() {
				w.Eval(script)
				closeNativeWindow(hwnd)
			})
			return
		case "getWindowState":
			reqArg, _ := json.Marshal(reqID)
			w.Dispatch(func() {
				maxNow := isWindowZoomed(hwnd)
				dataBytes, _ := json.Marshal(map[string]any{"maximized": maxNow, "shellVersion": strings.TrimPrefix(strings.TrimSpace(shellVersion), "v")})
				payloadArg, _ := json.Marshal(string(dataBytes))
				script := fmt.Sprintf("window.__monitorSetWindowMaximized && window.__monitorSetWindowMaximized(%t); window.__monitorResolveNative && window.__monitorResolveNative(%s, true, %s);", maxNow, string(reqArg), string(payloadArg))
				w.Eval(script)
			})
			return
		case "readClipboardText":
			reqArg, _ := json.Marshal(reqID)
			w.Dispatch(func() {
				text, clipErr := readWindowsClipboardText(hwnd)
				okLiteral := "true"
				var dataBytes []byte
				if clipErr != nil {
					okLiteral = "false"
					dataBytes, _ = json.Marshal(map[string]string{"error": clipErr.Error()})
				} else {
					dataBytes, _ = json.Marshal(map[string]string{"text": text})
				}
				payloadArg, _ := json.Marshal(string(dataBytes))
				script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, %s, %s);", string(reqArg), okLiteral, string(payloadArg))
				w.Eval(script)
			})
			return
		case "writeClipboardText":
			textVal := payload.Text
			reqArg, _ := json.Marshal(reqID)
			w.Dispatch(func() {
				clipErr := writeWindowsClipboardText(hwnd, textVal)
				okLiteral := "true"
				var dataBytes []byte
				if clipErr != nil {
					okLiteral = "false"
					dataBytes, _ = json.Marshal(map[string]string{"error": clipErr.Error()})
				} else {
					dataBytes, _ = json.Marshal(map[string]bool{"ok": true})
				}
				payloadArg, _ := json.Marshal(string(dataBytes))
				script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, %s, %s);", string(reqArg), okLiteral, string(payloadArg))
				w.Eval(script)
			})
			return
		}

		// 异步在独立 OS 线程运行模态对话框，避免阻塞 WebView2 WebMessageReceived 主线程
		go func() {
			var res any
			var err error
			switch action {
			case "pickSavePath":
				res, err = winPickSavePath(hwnd, payload.SuggestedName, payload.InitialDir)
			case "pickDirectory":
				res, err = winPickDirectory(hwnd, payload.InitialDir, payload.Prompt)
			case "revealInFinder":
				err = winRevealPath(payload.Path)
				res = map[string]bool{"ok": true}
			case "getMemoryStats":
				res = getWindowsMemoryStats()
			case "trimMemory":
				res = trimWindowsMemory()
			default:
				err = fmt.Errorf("不支持的原生操作: %s", action)
			}

			okLiteral := "true"
			var dataBytes []byte
			if err != nil {
				okLiteral = "false"
				dataBytes, _ = json.Marshal(map[string]string{"error": err.Error()})
			} else {
				dataBytes, _ = json.Marshal(res)
			}

			reqArg, _ := json.Marshal(reqID)
			payloadArg, _ := json.Marshal(string(dataBytes))
			script := fmt.Sprintf("window.__monitorResolveNative && window.__monitorResolveNative(%s, %s, %s);", string(reqArg), okLiteral, string(payloadArg))
			w.Dispatch(func() {
				w.Eval(script)
			})
		}()
	})
}

func openDesktopWindow(url string, initialReady bool, port int, onReady func(webview2.WebView), onBeforeQuit func()) error {
	dataDir := resolveDataDir()
	initialDark := loadSavedWindowsAppearance(dataDir)
	initWindowsDarkModePolicy(initialDark)

	webviewDataPath := filepath.Join(dataDir, "webview2")
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  webviewDataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitleMain,
			Width:  1280,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		return launchEdgeAppFallback(url, port, nil, onBeforeQuit)
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	var bridgeReady atomic.Bool
	winBoundsReady.Store(false)
	installCustomFrameSubclass(
		hwnd,
		func(maximized bool) {
			if !bridgeReady.Load() {
				return
			}
			script := fmt.Sprintf("window.__monitorSetWindowMaximized && window.__monitorSetWindowMaximized(%t);", maximized)
			w.Dispatch(func() {
				w.Eval(script)
			})
		},
		func() {
			saveWindowsBounds(hwnd, dataDir)
		},
	)
	applyNativeWindowStyle(hwnd, resolveIconPath(), initialDark)

	w.SetSize(980, 640, webview2.HintMin)
	if restored, restoredMaximized := applySavedWindowBounds(hwnd, dataDir); !restored {
		w.SetSize(1280, 820, webview2.HintNone)
	} else if restoredMaximized {
		// 应用进入消息循环前刷新最大化的无边框工作区尺寸
		applyNativeWindowAppearance(hwnd, initialDark)
	}
	winBoundsReady.Store(true)

	bindWindowsNativeBridge(w, dataDir)
	w.Init(buildWindowsDesktopInitScript())
	bridgeReady.Store(true)
	if initialReady {
		w.Navigate(url)
	} else {
		w.SetHtml(buildDesktopSplashHTML(initialDark))
	}

	// 进入消息循环后再次刷新非客户区外观，确保 Windows 10/11 无边框边框色与阴影就绪
	w.Dispatch(func() {
		applyNativeWindowAppearance(hwnd, initialDark)
	})

	if onReady != nil {
		go onReady(w)
	}

	w.Run()
	saveWindowsBounds(hwnd, dataDir)
	if onBeforeQuit != nil {
		onBeforeQuit()
	}
	return nil
}

func launchEdgeAppFallback(url string, port int, onReady func(), onBeforeQuit func()) error {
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
		return fmt.Errorf("未检测到 WebView2 Runtime 或 Microsoft Edge，请手动打开浏览器访问: %s", url)
	}

	waitForBackendHealth(port, 8*time.Second)

	userDataDir := filepath.Join(resolveDataDir(), "edge-profile")
	cmd := exec.Command(edgeExe,
		"--app="+url,
		"--user-data-dir="+userDataDir,
		"--window-size=1280,820",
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
