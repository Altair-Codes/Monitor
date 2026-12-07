//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	shcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	dwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")
	advapi32DLL = syscall.NewLazyDLL("advapi32.dll")
	gdi32DLL    = syscall.NewLazyDLL("gdi32.dll")
	psapiDLL    = syscall.NewLazyDLL("psapi.dll")

	procCreateMutexW                  = kernel32DLL.NewProc("CreateMutexW")
	procCloseHandle                   = kernel32DLL.NewProc("CloseHandle")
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
	procSetForegroundWindow           = user32DLL.NewProc("SetForegroundWindow")
	procLoadImageW                    = user32DLL.NewProc("LoadImageW")
	procSendMessageW                  = user32DLL.NewProc("SendMessageW")
	procMessageBoxW                   = user32DLL.NewProc("MessageBoxW")
	procSetWindowPos                  = user32DLL.NewProc("SetWindowPos")
	procRedrawWindow                  = user32DLL.NewProc("RedrawWindow")
	procSetClassLongPtrW              = user32DLL.NewProc("SetClassLongPtrW")
	procDwmSetWindowAttribute         = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procRegOpenKeyExW                 = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegQueryValueExW              = advapi32DLL.NewProc("RegQueryValueExW")
	procRegCloseKey                   = advapi32DLL.NewProc("RegCloseKey")
	procCreateSolidBrush              = gdi32DLL.NewProc("CreateSolidBrush")
	procDeleteObject                  = gdi32DLL.NewProc("DeleteObject")
	procGetProcessMemoryInfo          = psapiDLL.NewProc("GetProcessMemoryInfo")

	uxthemeOnce             sync.Once
	procAllowDarkModeWin    uintptr
	procSetPreferredAppMode uintptr
	procFlushMenuThemes     uintptr

	winBrushMu     sync.Mutex
	winClassBrush  uintptr
	winCorePID     atomic.Uint32
)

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

	swRestore = 9

	imageIcon       = 1
	lrLoadFromFile  = 0x00000010
	lrDefaultSize   = 0x00000040
	wmSetIcon       = 0x0080
	iconSmall       = 0
	iconBig         = 1
	mbOK            = 0x00000000
	mbIconError     = 0x00000010

	dwmwaUseImmersiveDarkModeLegacy = 19
	dwmwaUseImmersiveDarkMode       = 20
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
		procAllowDarkModeWin, _, _ = procGetProcAddress.Call(hMod, 133)
		procSetPreferredAppMode, _, _ = procGetProcAddress.Call(hMod, 135)
		procFlushMenuThemes, _, _ = procGetProcAddress.Call(hMod, 136)
	})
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

	// 1. 通知 uxtheme 更新非客户区与系统菜单主题（兼容 Windows 10 1903+ 与 Windows 11）
	initUxthemeProcs()
	var appMode uintptr = 3 // ForceLight
	var allowWin uintptr
	if dark {
		appMode = 2 // ForceDark
		allowWin = 1
	}
	if procSetPreferredAppMode != 0 {
		_, _, _ = syscall.SyscallN(procSetPreferredAppMode, appMode)
	}
	if procAllowDarkModeWin != 0 {
		_, _, _ = syscall.SyscallN(procAllowDarkModeWin, hwnd, allowWin)
	}
	if procFlushMenuThemes != 0 {
		_, _, _ = syscall.SyscallN(procFlushMenuThemes)
	}

	// 2. 设置 DWM 暗黑标题栏、标题文字色及外边框色，与前端顶栏保持一体（Win11 BGR / Win10 20&19 回退）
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

	if procDwmSetWindowAttribute.Find() == nil {
		r1, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
		if r1 != 0 {
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkModeLegacy, uintptr(unsafe.Pointer(&darkFlag)), unsafe.Sizeof(darkFlag))
		}
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionColor)), unsafe.Sizeof(captionColor))
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaTextColor, uintptr(unsafe.Pointer(&textColor)), unsafe.Sizeof(textColor))
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderColor)), unsafe.Sizeof(borderColor))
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

	// 4. 触发非客户区即时重绘，确保运行期切换「夜晚/白日/跟随系统」实时生效
	if procSetWindowPos.Find() == nil {
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	if procRedrawWindow.Find() == nil {
		_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwFrame|rdwUpdateNow)
	}
}

// applyNativeWindowStyle 初始化 Windows 10/11 原生标题栏外观（默认跟随系统）并设置窗口与任务栏图标
func applyNativeWindowStyle(hwnd uintptr, icoPath string) {
	if hwnd == 0 {
		return
	}

	applyNativeWindowAppearance(hwnd, isWindowsSystemDark())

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
