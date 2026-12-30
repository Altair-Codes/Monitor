//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	ntdllDLL    = syscall.NewLazyDLL("ntdll.dll")
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	shcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	dwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	advapi32DLL = syscall.NewLazyDLL("advapi32.dll")
	gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")
	psapiDLL    = syscall.NewLazyDLL("psapi.dll")

	procRtlGetNtVersionNumbers        = ntdllDLL.NewProc("RtlGetNtVersionNumbers")
	procCreateMutexW                  = kernel32DLL.NewProc("CreateMutexW")
	procCloseHandle                   = kernel32DLL.NewProc("CloseHandle")
	procGlobalAlloc                   = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalFree                    = kernel32DLL.NewProc("GlobalFree")
	procGlobalLock                    = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock                  = kernel32DLL.NewProc("GlobalUnlock")
	procLoadLibraryW                  = kernel32DLL.NewProc("LoadLibraryW")
	procGetProcAddress                = kernel32DLL.NewProc("GetProcAddress")
	procGetCurrentProcess             = kernel32DLL.NewProc("GetCurrentProcess")
	procOpenProcess                   = kernel32DLL.NewProc("OpenProcess")
	procSetProcessWorkingSetSize      = kernel32DLL.NewProc("SetProcessWorkingSetSize")
	procSetProcessDpiAwarenessContext = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareness        = shcoreDLL.NewProc("SetProcessDpiAwareness")
	procSetProcessDPIAware            = user32DLL.NewProc("SetProcessDPIAware")
	procFindWindowW                   = user32DLL.NewProc("FindWindowW")
	procShowWindow                    = user32DLL.NewProc("ShowWindow")
	procIsZoomed                      = user32DLL.NewProc("IsZoomed")
	procIsIconic                      = user32DLL.NewProc("IsIconic")
	procSetForegroundWindow           = user32DLL.NewProc("SetForegroundWindow")
	procGetForegroundWindow           = user32DLL.NewProc("GetForegroundWindow")
	procGetActiveWindow               = user32DLL.NewProc("GetActiveWindow")
	procGetWindowRect                 = user32DLL.NewProc("GetWindowRect")
	procGetWindowPlacement            = user32DLL.NewProc("GetWindowPlacement")
	procGetCursorPos                  = user32DLL.NewProc("GetCursorPos")
	procReleaseCapture                = user32DLL.NewProc("ReleaseCapture")
	procGetSystemMetrics              = user32DLL.NewProc("GetSystemMetrics")
	procGetAsyncKeyState              = user32DLL.NewProc("GetAsyncKeyState")
	procLoadImageW                    = user32DLL.NewProc("LoadImageW")
	procSendMessageW                  = user32DLL.NewProc("SendMessageW")
	procPostMessageW                  = user32DLL.NewProc("PostMessageW")
	procOpenClipboard                 = user32DLL.NewProc("OpenClipboard")
	procCloseClipboard                = user32DLL.NewProc("CloseClipboard")
	procEmptyClipboard                = user32DLL.NewProc("EmptyClipboard")
	procGetClipboardData              = user32DLL.NewProc("GetClipboardData")
	procSetClipboardData              = user32DLL.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable    = user32DLL.NewProc("IsClipboardFormatAvailable")
	procMessageBoxW                   = user32DLL.NewProc("MessageBoxW")
	procSetWindowPos                  = user32DLL.NewProc("SetWindowPos")
	procRedrawWindow                  = user32DLL.NewProc("RedrawWindow")
	procSetClassLongPtrW              = user32DLL.NewProc("SetClassLongPtrW")
	procSetWindowLongPtrW             = user32DLL.NewProc("SetWindowLongPtrW")
	procCallWindowProcW               = user32DLL.NewProc("CallWindowProcW")
	procMonitorFromWindow             = user32DLL.NewProc("MonitorFromWindow")
	procMonitorFromRect               = user32DLL.NewProc("MonitorFromRect")
	procGetMonitorInfoW               = user32DLL.NewProc("GetMonitorInfoW")
	procSetPropW                      = user32DLL.NewProc("SetPropW")
	procDwmSetWindowAttribute         = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrameIntoClientArea  = dwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")
	procDwmFlush                      = dwmapiDLL.NewProc("DwmFlush")
	procRegOpenKeyExW                 = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegQueryValueExW              = advapi32DLL.NewProc("RegQueryValueExW")
	procRegCloseKey                   = advapi32DLL.NewProc("RegCloseKey")
	procCreateSolidBrush              = gdi32DLL.NewProc("CreateSolidBrush")
	procDeleteObject                  = gdi32DLL.NewProc("DeleteObject")
	procGetProcessMemoryInfo          = psapiDLL.NewProc("GetProcessMemoryInfo")

	uxthemeOnce             sync.Once
	procRefreshPolicyState  uintptr
	procAllowDarkModeWin    uintptr
	procSetPreferredAppMode uintptr
	procFlushMenuThemes     uintptr

	winBrushMu           sync.Mutex
	winClassBrush        uintptr
	winCorePID           atomic.Uint32
	winBoundsReady       atomic.Bool
	winBoundsMu          sync.Mutex
	winLastSavedBounds   *windowsBoundsState
	winSubclassMu        sync.Mutex
	winPrevWndProc       uintptr
	winCustomCallback    uintptr
	winMaxStateHandler   func(bool)
	winBoundsSaveHandler func()
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winPoint struct {
	X int32
	Y int32
}

type winWindowPlacement struct {
	Length           uint32
	Flags            uint32
	ShowCmd          uint32
	PtMinPosition    winPoint
	PtMaxPosition    winPoint
	RcNormalPosition winRect
}

type winNCCalcSizeParams struct {
	Rgrc  [3]winRect
	Lppos uintptr
}

type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type winMargins struct {
	CxLeftWidth    int32
	CxRightWidth   int32
	CyTopHeight    int32
	CyBottomHeight int32
}

type winProcessMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

const (
	winProcessQueryLimitedInfo = 0x1000
	winProcessSetQuota         = 0x0100
)

const (
	errorAlreadyExists = 183

	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

	imageIcon       = 1
	lrLoadFromFile  = 0x00000010
	lrDefaultSize   = 0x00000040
	wmSize          = 0x0005
	wmClose         = 0x0010
	wmSetIcon       = 0x0080
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	wmNCPaint       = 0x0085
	wmNCActivate    = 0x0086
	wmNCLButtonDown = 0x00A1
	wmExitSizeMove  = 0x0232
	swShowMaximized = 3
	iconSmall       = 0
	iconBig         = 1
	mbOK            = 0x00000000
	mbIconError     = 0x00000010

	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17

	sizeRestored  = 0
	sizeMaximized = 2
	smSwapButton  = 23
	vkLButton     = 0x01
	vkRButton     = 0x02

	monitorDefaultToNearest = 2

	dwmwaUseImmersiveDarkModeLegacy = 19
	dwmwaUseImmersiveDarkMode       = 20
	dwmwaWindowCornerPreference     = 33
	dwmwcpRound                     = 2
	dwmwaBorderColor                = 34
	dwmwaCaptionColor               = 35
	dwmwaTextColor                  = 36

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	rdwInvalidate = 0x0001
	rdwUpdateNow  = 0x0100
	rdwFrame      = 0x0400

	hkeyCurrentUser = ^uintptr(0x7FFFFFFE) // HKEY_CURRENT_USER (0xFFFFFFFF80000001 on amd64)
	regKeyRead      = uintptr(0x20019)
)

// enableHighDPI 开启 PerMonitorV2 高清缩放感知，避免高分屏文字发虚
func enableHighDPI() {
	dpiPerMonitorAwareV2 := ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
	if procSetProcessDpiAwarenessContext.Find() == nil {
		r1, _, _ := procSetProcessDpiAwarenessContext.Call(dpiPerMonitorAwareV2)
		if r1 != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		r1, _, _ := procSetProcessDpiAwareness.Call(2)
		if r1 == 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

// ensureSingleInstance 保证全局单实例；若已有窗口存在则自动还原并前置
func ensureSingleInstance(windowTitle string) (uintptr, bool) {
	mutexName, err := syscall.UTF16PtrFromString("Local\\MultiServerMonitorSingleInstance")
	if err != nil {
		return 0, true
	}
	handle, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
	if handle != 0 && callErr == syscall.Errno(errorAlreadyExists) {
		_, _, _ = procCloseHandle.Call(handle)
		if titlePtr, err := syscall.UTF16PtrFromString(windowTitle); err == nil {
			hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
			if hwnd != 0 {
				_, _, _ = procShowWindow.Call(hwnd, swRestore)
				_, _, _ = procSetForegroundWindow.Call(hwnd)
			}
		}
		return 0, false
	}
	return handle, true
}

func releaseMutex(handle uintptr) {
	if handle != 0 {
		_, _, _ = procCloseHandle.Call(handle)
	}
}

func resolveIconPath() string {
	exePath, err := os.Executable()
	if err != nil {
		return ""
	}
	candidate := filepath.Join(filepath.Dir(exePath), "AppIcon.ico")
	if fileExists(candidate) {
		return candidate
	}
	return ""
}

func initUxthemeProcs() {
	uxthemeOnce.Do(func() {
		namePtr, err := syscall.UTF16PtrFromString("uxtheme.dll")
		if err != nil {
			return
		}
		hMod, _, _ := procLoadLibraryW.Call(uintptr(unsafe.Pointer(namePtr)))
		if hMod == 0 {
			return
		}
		procRefreshPolicyState, _, _ = procGetProcAddress.Call(hMod, 104)
		procAllowDarkModeWin, _, _ = procGetProcAddress.Call(hMod, 133)
		procSetPreferredAppMode, _, _ = procGetProcAddress.Call(hMod, 135)
		procFlushMenuThemes, _, _ = procGetProcAddress.Call(hMod, 136)
	})
}

func getWindowsNTVersion() (major, minor, build uint32) {
	if procRtlGetNtVersionNumbers.Find() != nil {
		return 0, 0, 0
	}
	_, _, _ = procRtlGetNtVersionNumbers.Call(
		uintptr(unsafe.Pointer(&major)),
		uintptr(unsafe.Pointer(&minor)),
		uintptr(unsafe.Pointer(&build)),
	)
	build &= 0xFFFF
	return major, minor, build
}

type windowsAppearanceState struct {
	Mode     string `json:"mode"`
	Resolved string `json:"resolved"`
	Dark     bool   `json:"dark"`
}

type windowsBoundsState struct {
	X         int32 `json:"x"`
	Y         int32 `json:"y"`
	Width     int32 `json:"width"`
	Height    int32 `json:"height"`
	Maximized bool  `json:"maximized"`
}

func resolveWindowStatePath(dataDir string) string {
	return filepath.Join(dataDir, "window_state.json")
}

func isWindowMinimized(hwnd uintptr) bool {
	if hwnd == 0 || procIsIconic.Find() != nil {
		return false
	}
	r1, _, _ := procIsIconic.Call(hwnd)
	return r1 != 0
}

func captureWindowBounds(hwnd uintptr) (windowsBoundsState, bool) {
	if hwnd == 0 || isWindowMinimized(hwnd) {
		return windowsBoundsState{}, false
	}
	if procGetWindowPlacement.Find() == nil {
		var wp winWindowPlacement
		wp.Length = uint32(unsafe.Sizeof(wp))
		r1, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
		if r1 != 0 {
			rc := wp.RcNormalPosition
			w := rc.Right - rc.Left
			h := rc.Bottom - rc.Top
			if w >= 400 && h >= 300 {
				return windowsBoundsState{
					X:         rc.Left,
					Y:         rc.Top,
					Width:     w,
					Height:    h,
					Maximized: wp.ShowCmd == swShowMaximized || isWindowZoomed(hwnd),
				}, true
			}
		}
	}
	if procGetWindowRect.Find() == nil {
		var wr winRect
		r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		if r1 != 0 {
			w := wr.Right - wr.Left
			h := wr.Bottom - wr.Top
			if w >= 400 && h >= 300 {
				return windowsBoundsState{
					X:         wr.Left,
					Y:         wr.Top,
					Width:     w,
					Height:    h,
					Maximized: isWindowZoomed(hwnd),
				}, true
			}
		}
	}
	return windowsBoundsState{}, false
}

func saveWindowsBounds(hwnd uintptr, dataDir string) {
	if !winBoundsReady.Load() || strings.TrimSpace(dataDir) == "" {
		return
	}
	state, ok := captureWindowBounds(hwnd)
	if !ok {
		return
	}
	winBoundsMu.Lock()
	if winLastSavedBounds != nil && *winLastSavedBounds == state {
		winBoundsMu.Unlock()
		return
	}
	copied := state
	winLastSavedBounds = &copied
	winBoundsMu.Unlock()

	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	path := resolveWindowStatePath(dataDir)
	tmpFile, err := os.CreateTemp(dataDir, ".window_state.*.tmp")
	if err != nil {
		_ = os.WriteFile(path, data, 0644)
		return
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
		return
	}
	if err := tmpFile.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpName, path); err == nil {
		cleanup = false
	}
}

func clampRectToMonitorWork(rc winRect, work winRect) (x, y, w, h int32) {
	const minW = int32(980)
	const minH = int32(640)

	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	if workW <= 0 || workH <= 0 {
		return rc.Left, rc.Top, rc.Right - rc.Left, rc.Bottom - rc.Top
	}

	w = rc.Right - rc.Left
	h = rc.Bottom - rc.Top
	if w < minW {
		w = minW
	}
	if h < minH {
		h = minH
	}
	if w > workW {
		w = workW
	}
	if h > workH {
		h = workH
	}

	// 若原窗口坐标完全脱离可见工作区（如外接显示器拔出），自动居中至最近有效屏幕
	offScreen := rc.Right < work.Left+80 || rc.Left > work.Right-80 || rc.Bottom < work.Top+60 || rc.Top > work.Bottom-60
	if offScreen {
		x = work.Left + (workW-w)/2
		y = work.Top + (workH-h)/2
		return x, y, w, h
	}

	x = rc.Left
	y = rc.Top
	if x < work.Left {
		x = work.Left
	}
	if y < work.Top {
		y = work.Top
	}
	if x+w > work.Right {
		x = work.Right - w
	}
	if y+h > work.Bottom {
		y = work.Bottom - h
	}
	return x, y, w, h
}

func applySavedWindowBounds(hwnd uintptr, dataDir string) (applied bool, maximized bool) {
	if hwnd == 0 || strings.TrimSpace(dataDir) == "" {
		return false, false
	}
	raw, err := os.ReadFile(resolveWindowStatePath(dataDir))
	if err != nil {
		return false, false
	}
	var state windowsBoundsState
	if err := json.Unmarshal(raw, &state); err != nil || state.Width <= 0 || state.Height <= 0 {
		return false, false
	}

	targetRect := winRect{
		Left:   state.X,
		Top:    state.Y,
		Right:  state.X + state.Width,
		Bottom: state.Y + state.Height,
	}

	var work winRect
	hasWork := false
	if procMonitorFromRect.Find() == nil && procGetMonitorInfoW.Find() == nil {
		hMon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&targetRect)), monitorDefaultToNearest)
		if hMon != 0 {
			var mi winMonitorInfo
			mi.CbSize = uint32(unsafe.Sizeof(mi))
			r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
			if r1 != 0 {
				work = mi.RcWork
				hasWork = true
			}
		}
	}
	if !hasWork {
		work, hasWork = getMonitorWorkRect(hwnd)
	}

	x, y, w, h := state.X, state.Y, state.Width, state.Height
	if hasWork {
		x, y, w, h = clampRectToMonitorWork(targetRect, work)
	} else {
		if w < 980 {
			w = 980
		}
		if h < 640 {
			h = 640
		}
	}

	if procSetWindowPos.Find() == nil {
		_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	}
	if state.Maximized && procShowWindow.Find() == nil {
		_, _, _ = procShowWindow.Call(hwnd, swMaximize)
	}

	normalized := windowsBoundsState{
		X:         x,
		Y:         y,
		Width:     w,
		Height:    h,
		Maximized: state.Maximized,
	}
	winBoundsMu.Lock()
	winLastSavedBounds = &normalized
	winBoundsMu.Unlock()

	return true, state.Maximized
}

func resolveAppearanceStatePath(dataDir string) string {
	return filepath.Join(dataDir, "appearance.json")
}

func loadSavedWindowsAppearance(dataDir string) bool {
	raw, err := os.ReadFile(resolveAppearanceStatePath(dataDir))
	if err != nil {
		return isWindowsSystemDark()
	}
	var state windowsAppearanceState
	if err := json.Unmarshal(raw, &state); err != nil {
		return isWindowsSystemDark()
	}
	mode := strings.ToLower(strings.TrimSpace(state.Mode))
	if mode == "dark" {
		return true
	}
	if mode == "light" {
		return false
	}
	return isWindowsSystemDark()
}

func saveWindowsAppearance(dataDir, mode, resolved string, dark bool) {
	state := windowsAppearanceState{
		Mode:     strings.ToLower(strings.TrimSpace(mode)),
		Resolved: strings.ToLower(strings.TrimSpace(resolved)),
		Dark:     dark,
	}
	if data, err := json.Marshal(state); err == nil {
		_ = os.WriteFile(resolveAppearanceStatePath(dataDir), data, 0644)
	}
}

func supportsWindowsDarkUxTheme(major, build uint32) bool {
	return major > 10 || (major == 10 && build >= 17763)
}

func applyUxthemeAppDarkPolicy(dark bool, major, build uint32) {
	if !supportsWindowsDarkUxTheme(major, build) {
		return
	}
	initUxthemeProcs()
	if procSetPreferredAppMode != 0 {
		var appMode uintptr
		if major == 10 && build < 18362 {
			// Windows 10 1809: ordinal 135 为 AllowDarkModeForApp(BOOL)
			if dark {
				appMode = 1
			}
		} else {
			// Windows 10 1903+ 与 Windows 11: SetPreferredAppMode (2=ForceDark, 3=ForceLight)
			appMode = 3
			if dark {
				appMode = 2
			}
		}
		_, _, _ = syscall.SyscallN(procSetPreferredAppMode, appMode)
	}
	if procRefreshPolicyState != 0 {
		_, _, _ = syscall.SyscallN(procRefreshPolicyState)
	}
}

// initWindowsDarkModePolicy 在创建任何窗口前预置进程级暗黑主题策略（确保 Win10/11 首次绘制即生效）
func initWindowsDarkModePolicy(dark bool) {
	major, _, build := getWindowsNTVersion()
	applyUxthemeAppDarkPolicy(dark, major, build)
}

func isWindowActive(hwnd uintptr) bool {
	if procGetForegroundWindow.Find() == nil {
		fg, _, _ := procGetForegroundWindow.Call()
		if fg == hwnd {
			return true
		}
	}
	if procGetActiveWindow.Find() == nil {
		act, _, _ := procGetActiveWindow.Call()
		if act == hwnd {
			return true
		}
	}
	return false
}

// isWindowsSystemDark 读取当前 Windows 系统个性化「应用模式」是否为深色
func isWindowsSystemDark() bool {
	if procRegOpenKeyExW.Find() != nil || procRegQueryValueExW.Find() != nil || procRegCloseKey.Find() != nil {
		return false
	}
	subKey, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err != nil {
		return false
	}
	var hKey uintptr
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		regKeyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 || hKey == 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valName, err := syscall.UTF16PtrFromString("AppsUseLightTheme")
	if err != nil {
		return false
	}
	var valType uint32
	var data uint32
	dataSize := uint32(unsafe.Sizeof(data))
	r2, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&valType)),
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&dataSize)),
	)
	if r2 != 0 {
		return false
	}
	return data == 0
}

func resolveWindowsDarkMode(mode, resolved string) bool {
	switch strings.ToLower(strings.TrimSpace(resolved)) {
	case "dark":
		return true
	case "light":
		return false
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "dark":
		return true
	case "light":
		return false
	default:
		return isWindowsSystemDark()
	}
}

// applyNativeWindowAppearance 动态切换 Windows 10/11 原生标题栏、控制按钮与边框深浅外观
func applyNativeWindowAppearance(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}

	major, minor, build := getWindowsNTVersion()

	// 1. 通知 uxtheme 更新进程与应用窗口深浅色策略并刷新菜单主题（兼容 Win10 1809/1903+ 与 Win11）
	applyUxthemeAppDarkPolicy(dark, major, build)
	var allowWin uintptr
	if dark {
		allowWin = 1
	}
	if supportsWindowsDarkUxTheme(major, build) {
		if procAllowDarkModeWin != 0 {
			_, _, _ = syscall.SyscallN(procAllowDarkModeWin, hwnd, allowWin)
		}
		if procFlushMenuThemes != 0 {
			_, _, _ = syscall.SyscallN(procFlushMenuThemes)
		}
	}

	// 兼容 Windows 10 1809/1903/1909 标题栏沉浸深色属性
	if procSetPropW.Find() == nil {
		if propName, err := syscall.UTF16PtrFromString("UseImmersiveDarkModeColors"); err == nil {
			_, _, _ = procSetPropW.Call(hwnd, uintptr(unsafe.Pointer(propName)), allowWin)
		}
	}

	// 2. 设置 DWM 暗黑标题栏、标题文字色及外边框色（Win10 1903用19 / Win10 2004+与Win11用20 / Win11用34-36）
	var captionColor uint32 = 0x00FFFFFF // #FFFFFF（白天模式纯白）
	var textColor uint32 = 0x001D1D1D    // #1D1D1F
	var borderColor uint32 = 0x00EAE5E5  // #E5E5EA
	var darkFlag uint32
	if dark {
		darkFlag = 1
		captionColor = 0x00221B18 // #181B22（夜晚模式与顶栏 --bg-toolbar 一致）
		textColor = 0x00F9F5F1    // #F1F5F9
		borderColor = 0x002E2420  // #20242E（消除外围浅色白边）
	}

	var hrDark, hrCaption uintptr
	if procDwmSetWindowAttribute.Find() == nil {
		if build > 0 && build < 19041 {
			hrDark, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkModeLegacy, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
			if hrDark != 0 {
				hrDark, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
			}
		} else {
			hrDark, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
			if hrDark != 0 {
				hrDark, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkModeLegacy, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
			}
		}
		if build == 0 || build >= 22000 {
			cornerPref := uint32(dwmwcpRound)
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))
			hrCaption, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionColor)), unsafe.Sizeof(captionColor))
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaTextColor, uintptr(unsafe.Pointer(&textColor)), unsafe.Sizeof(textColor))
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderColor)), unsafe.Sizeof(borderColor))
		}
	}

	// 2.5 扩展 1px 底部 DWM 阴影边界以保留无边框窗口的原生阴影与边框层次
	if procDwmExtendFrameIntoClientArea.Find() == nil {
		margins := winMargins{CyBottomHeight: 1}
		_, _, _ = procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
	}

	// 3. 同步窗口类背景画刷，避免缩放/加载瞬间底色白闪
	if procCreateSolidBrush.Find() == nil && procSetClassLongPtrW.Find() == nil {
		brush, _, _ := procCreateSolidBrush.Call(uintptr(captionColor))
		if brush != 0 {
			gclpHbrBackground := ^uintptr(9) // -10
			_, _, _ = procSetClassLongPtrW.Call(hwnd, gclpHbrBackground, brush)
			winBrushMu.Lock()
			oldBrush := winClassBrush
			winClassBrush = brush
			winBrushMu.Unlock()
			if oldBrush != 0 && procDeleteObject.Find() == nil {
				_, _, _ = procDeleteObject.Call(oldBrush)
			}
		}
	}

	// 4. 触发非客户区即时重绘：Windows 10 在 ShowWindow 后必须通过 WM_NCACTIVATE 切换触发 DWM 重绘标题栏
	if procSetWindowPos.Find() == nil {
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	if procSendMessageW.Find() == nil {
		if isWindowActive(hwnd) {
			_, _, _ = procSendMessageW.Call(hwnd, wmNCActivate, 0, 0)
			_, _, _ = procSendMessageW.Call(hwnd, wmNCActivate, 1, 0)
		} else {
			_, _, _ = procSendMessageW.Call(hwnd, wmNCActivate, 1, 0)
			_, _, _ = procSendMessageW.Call(hwnd, wmNCActivate, 0, 0)
		}
	}
	if procRedrawWindow.Find() == nil {
		_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwFrame|rdwUpdateNow)
	}
	if procDwmFlush.Find() == nil {
		_, _, _ = procDwmFlush.Call()
	}

	log.Printf("已应用 Windows 一体化标题栏外观: dark=%v win=%d.%d.%d hrDark=0x%x hrCaption=0x%x", dark, major, minor, build, hrDark, hrCaption)
}

func isWindowZoomed(hwnd uintptr) bool {
	if hwnd == 0 || procIsZoomed.Find() != nil {
		return false
	}
	r1, _, _ := procIsZoomed.Call(hwnd)
	return r1 != 0
}

func getMonitorWorkRect(hwnd uintptr) (winRect, bool) {
	if hwnd == 0 || procMonitorFromWindow.Find() != nil || procGetMonitorInfoW.Find() != nil {
		return winRect{}, false
	}
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon == 0 {
		return winRect{}, false
	}
	var mi winMonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	r1, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	if r1 == 0 {
		return winRect{}, false
	}
	work := mi.RcWork
	// 自动隐藏任务栏场景预留 1px 触发边缘
	if work == mi.RcMonitor && work.Bottom > work.Top+1 {
		work.Bottom--
	}
	return work, true
}

func winCustomFrameWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmNCCalcSize:
		if wp != 0 && lp != 0 {
			if isWindowZoomed(hwnd) {
				if work, ok := getMonitorWorkRect(hwnd); ok {
					params := *(**winNCCalcSizeParams)(unsafe.Pointer(&lp))
					params.Rgrc[0] = work
				}
			}
			return 0
		}
	case wmNCActivate:
		// 阻止 DefWindowProc 在无标题栏窗口切换焦点时闪绘旧式浅色边框
		return 1
	case wmNCPaint:
		return 0
	case wmNCHitTest:
		if !isWindowZoomed(hwnd) && procGetWindowRect.Find() == nil {
			var wr winRect
			r1, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
			if r1 != 0 {
				x := int32(int16(lp & 0xFFFF))
				y := int32(int16((lp >> 16) & 0xFFFF))
				const edge = int32(6)
				onLeft := x >= wr.Left && x < wr.Left+edge
				onRight := x <= wr.Right && x > wr.Right-edge
				onTop := y >= wr.Top && y < wr.Top+edge
				onBottom := y <= wr.Bottom && y > wr.Bottom-edge
				switch {
				case onTop && onLeft:
					return htTopLeft
				case onTop && onRight:
					return htTopRight
				case onBottom && onLeft:
					return htBottomLeft
				case onBottom && onRight:
					return htBottomRight
				case onLeft:
					return htLeft
				case onRight:
					return htRight
				case onTop:
					return htTop
				case onBottom:
					return htBottom
				}
			}
		}
	case wmSize:
		winSubclassMu.Lock()
		prev := winPrevWndProc
		handler := winMaxStateHandler
		boundsSave := winBoundsSaveHandler
		winSubclassMu.Unlock()
		var ret uintptr
		if prev != 0 && procCallWindowProcW.Find() == nil {
			ret, _, _ = procCallWindowProcW.Call(prev, hwnd, msg, wp, lp)
		}
		if wp == sizeMaximized || wp == sizeRestored {
			if handler != nil {
				handler(wp == sizeMaximized)
			}
			if boundsSave != nil {
				boundsSave()
			}
		}
		return ret
	case wmExitSizeMove:
		winSubclassMu.Lock()
		prev := winPrevWndProc
		boundsSave := winBoundsSaveHandler
		winSubclassMu.Unlock()
		var ret uintptr
		if prev != 0 && procCallWindowProcW.Find() == nil {
			ret, _, _ = procCallWindowProcW.Call(prev, hwnd, msg, wp, lp)
		}
		if boundsSave != nil {
			boundsSave()
		}
		return ret
	case wmClose:
		winSubclassMu.Lock()
		prev := winPrevWndProc
		boundsSave := winBoundsSaveHandler
		winSubclassMu.Unlock()
		if boundsSave != nil {
			boundsSave()
		}
		if prev != 0 && procCallWindowProcW.Find() == nil {
			ret, _, _ := procCallWindowProcW.Call(prev, hwnd, msg, wp, lp)
			return ret
		}
		return 0
	}

	winSubclassMu.Lock()
	prev := winPrevWndProc
	winSubclassMu.Unlock()
	if prev != 0 && procCallWindowProcW.Find() == nil {
		ret, _, _ := procCallWindowProcW.Call(prev, hwnd, msg, wp, lp)
		return ret
	}
	return 0
}

// installCustomFrameSubclass 挂载无边框一体化窗口消息子类，消除系统白色标题栏并保留原生缩放/贴靠/位置记忆能力
func installCustomFrameSubclass(hwnd uintptr, onMaximizedChange func(bool), onBoundsChange func()) {
	if hwnd == 0 || procSetWindowLongPtrW.Find() != nil || procCallWindowProcW.Find() != nil {
		return
	}
	winSubclassMu.Lock()
	winMaxStateHandler = onMaximizedChange
	winBoundsSaveHandler = onBoundsChange
	if winCustomCallback == 0 {
		winCustomCallback = syscall.NewCallback(winCustomFrameWndProc)
	}
	cb := winCustomCallback
	winSubclassMu.Unlock()

	gwlpWndProc := ^uintptr(3) // -4
	prev, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, cb)
	if prev != 0 {
		winSubclassMu.Lock()
		winPrevWndProc = prev
		winSubclassMu.Unlock()
	}
	if procSetWindowPos.Find() == nil {
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
}

func isPrimaryMouseButtonDown() bool {
	if procGetAsyncKeyState.Find() != nil {
		return true
	}
	vk := uintptr(vkLButton)
	if procGetSystemMetrics.Find() == nil {
		swapped, _, _ := procGetSystemMetrics.Call(smSwapButton)
		if swapped != 0 {
			vk = uintptr(vkRButton)
		}
	}
	state, _, _ := procGetAsyncKeyState.Call(vk)
	return (uint16(state) & 0x8000) != 0
}

func cursorScreenLParam() uintptr {
	if procGetCursorPos.Find() != nil {
		return 0
	}
	var pt winPoint
	r1, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r1 == 0 {
		return 0
	}
	return uintptr(uint16(int16(pt.X))) | (uintptr(uint16(int16(pt.Y))) << 16)
}

func startNativeWindowDrag(hwnd uintptr) {
	if hwnd == 0 || !isPrimaryMouseButtonDown() {
		return
	}
	if procReleaseCapture.Find() == nil {
		_, _, _ = procReleaseCapture.Call()
	}
	if procSendMessageW.Find() == nil {
		_, _, _ = procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, cursorScreenLParam())
	}
}

func startNativeWindowResize(hwnd uintptr, hitTest int) {
	if hwnd == 0 || hitTest < htLeft || hitTest > htBottomRight || isWindowZoomed(hwnd) || !isPrimaryMouseButtonDown() {
		return
	}
	if procReleaseCapture.Find() == nil {
		_, _, _ = procReleaseCapture.Call()
	}
	if procSendMessageW.Find() == nil {
		_, _, _ = procSendMessageW.Call(hwnd, wmNCLButtonDown, uintptr(hitTest), cursorScreenLParam())
	}
}

func minimizeNativeWindow(hwnd uintptr) {
	if hwnd != 0 && procShowWindow.Find() == nil {
		_, _, _ = procShowWindow.Call(hwnd, swMinimize)
	}
}

func toggleMaximizeNativeWindow(hwnd uintptr) bool {
	if hwnd == 0 || procShowWindow.Find() != nil {
		return false
	}
	if isWindowZoomed(hwnd) {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
		return false
	}
	_, _, _ = procShowWindow.Call(hwnd, swMaximize)
	return true
}

func closeNativeWindow(hwnd uintptr) {
	if hwnd != 0 && procPostMessageW.Find() == nil {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

// applyNativeWindowStyle 初始化 Windows 10/11 原生标题栏外观并设置窗口与任务栏图标
func applyNativeWindowStyle(hwnd uintptr, icoPath string, initialDark bool) {
	if hwnd == 0 {
		return
	}

	applyNativeWindowAppearance(hwnd, initialDark)

	// 2. 加载自定义 AppIcon.ico 并绑定大小图标（WM_SETICON）
	if icoPath != "" && fileExists(icoPath) {
		if pathPtr, err := syscall.UTF16PtrFromString(icoPath); err == nil {
			flags := uintptr(lrLoadFromFile | lrDefaultSize)
			bigIcon, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(pathPtr)), imageIcon, 0, 0, flags)
			if bigIcon != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
			}
			smallIcon, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(pathPtr)), imageIcon, 16, 16, lrLoadFromFile)
			if smallIcon != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
			} else if bigIcon != 0 {
				_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, bigIcon)
			}
		}
	}
}

func showErrorDialog(title, message string) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(message)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbOK|mbIconError)
}

func setWindowsCorePID(pid int) {
	if pid <= 0 {
		winCorePID.Store(0)
		return
	}
	winCorePID.Store(uint32(pid))
}

func readProcessHandleMemory(hProc uintptr) uint64 {
	if hProc == 0 || procGetProcessMemoryInfo.Find() != nil {
		return 0
	}
	var pmc winProcessMemoryCountersEx
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	r1, _, _ := procGetProcessMemoryInfo.Call(hProc, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
	if r1 == 0 {
		return 0
	}
	if pmc.PrivateUsage > 0 {
		return uint64(pmc.PrivateUsage)
	}
	return uint64(pmc.WorkingSetSize)
}

func getWindowsMemoryStats() map[string]any {
	var shellBytes uint64
	if procGetCurrentProcess.Find() == nil {
		hSelf, _, _ := procGetCurrentProcess.Call()
		shellBytes = readProcessHandleMemory(hSelf)
	}
	var coreBytes uint64
	if pid := winCorePID.Load(); pid > 0 && procOpenProcess.Find() == nil {
		hCore, _, _ := procOpenProcess.Call(winProcessQueryLimitedInfo, 0, uintptr(pid))
		if hCore != 0 {
			coreBytes = readProcessHandleMemory(hCore)
			_, _, _ = procCloseHandle.Call(hCore)
		}
	}
	return map[string]any{
		"platform":   "windows",
		"shellBytes": shellBytes,
		"coreBytes":  coreBytes,
		"totalBytes": shellBytes + coreBytes,
	}
}

func trimWindowsMemory() map[string]any {
	if procSetProcessWorkingSetSize.Find() == nil {
		maxMask := ^uintptr(0)
		if procGetCurrentProcess.Find() == nil {
			hSelf, _, _ := procGetCurrentProcess.Call()
			if hSelf != 0 {
				_, _, _ = procSetProcessWorkingSetSize.Call(hSelf, maxMask, maxMask)
			}
		}
		if pid := winCorePID.Load(); pid > 0 && procOpenProcess.Find() == nil {
			hCore, _, _ := procOpenProcess.Call(winProcessQueryLimitedInfo|winProcessSetQuota, 0, uintptr(pid))
			if hCore != 0 {
				_, _, _ = procSetProcessWorkingSetSize.Call(hCore, maxMask, maxMask)
				_, _, _ = procCloseHandle.Call(hCore)
			}
		}
	}
	return getWindowsMemoryStats()
}

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

func openWindowsClipboard(hwnd uintptr) bool {
	if procOpenClipboard.Find() != nil {
		return false
	}
	for i := 0; i < 6; i++ {
		r1, _, _ := procOpenClipboard.Call(hwnd)
		if r1 != 0 {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

// readWindowsClipboardText 通过 Win32 API 直接读取系统 Unicode 剪贴板，避免 WebView2 下 navigator.clipboard.readText 权限受限
func readWindowsClipboardText(hwnd uintptr) (string, error) {
	if procIsClipboardFormatAvailable.Find() == nil {
		avail, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText)
		if avail == 0 {
			return "", nil
		}
	}
	if !openWindowsClipboard(hwnd) {
		return "", fmt.Errorf("无法打开 Windows 剪贴板")
	}
	defer procCloseClipboard.Call()

	hData, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if hData == 0 {
		return "", nil
	}
	ptr, _, _ := procGlobalLock.Call(hData)
	if ptr == 0 {
		return "", fmt.Errorf("锁定剪贴板内存失败")
	}
	defer procGlobalUnlock.Call(hData)

	const maxUTF16Units = 4 * 1024 * 1024
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), maxUTF16Units)
	n := 0
	for n < maxUTF16Units && u16[n] != 0 {
		n++
	}
	if n == 0 {
		return "", nil
	}
	return string(utf16.Decode(u16[:n])), nil
}

// writeWindowsClipboardText 通过 Win32 API 写入系统 Unicode 剪贴板
func writeWindowsClipboardText(hwnd uintptr, text string) error {
	if !openWindowsClipboard(hwnd) {
		return fmt.Errorf("无法打开 Windows 剪贴板")
	}
	defer procCloseClipboard.Call()

	_, _, _ = procEmptyClipboard.Call()
	encoded := utf16.Encode([]rune(text))
	encoded = append(encoded, 0)
	byteLen := uintptr(len(encoded) * 2)

	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("分配剪贴板内存失败")
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("锁定剪贴板写入内存失败")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(encoded))
	copy(dst, encoded)
	_, _, _ = procGlobalUnlock.Call(hMem)

	r1, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem)
	if r1 == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("写入 Windows 剪贴板失败")
	}
	return nil
}
