//go:build windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")
	user32DLL   = syscall.NewLazyDLL("user32.dll")
	shcoreDLL   = syscall.NewLazyDLL("shcore.dll")
	dwmapiDLL   = syscall.NewLazyDLL("dwmapi.dll")

	procCreateMutexW                   = kernel32DLL.NewProc("CreateMutexW")
	procCloseHandle                    = kernel32DLL.NewProc("CloseHandle")
	procSetProcessDpiAwarenessContext  = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareness         = shcoreDLL.NewProc("SetProcessDpiAwareness")
	procSetProcessDPIAware             = user32DLL.NewProc("SetProcessDPIAware")
	procFindWindowW                    = user32DLL.NewProc("FindWindowW")
	procShowWindow                     = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow            = user32DLL.NewProc("SetForegroundWindow")
	procLoadImageW                     = user32DLL.NewProc("LoadImageW")
	procSendMessageW                   = user32DLL.NewProc("SendMessageW")
	procMessageBoxW                    = user32DLL.NewProc("MessageBoxW")
	procDwmSetWindowAttribute          = dwmapiDLL.NewProc("DwmSetWindowAttribute")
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

	dwmwaUseImmersiveDarkMode = 20
	dwmwaCaptionColor         = 35
	dwmwaTextColor            = 36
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

// applyNativeWindowStyle 美化 Windows 10/11 原生标题栏配色并设置窗口与任务栏图标
func applyNativeWindowStyle(hwnd uintptr, icoPath string) {
	if hwnd == 0 {
		return
	}

	// 1. 浅色原生标题栏（#F6F7F8 背景 + #1D1D1F 文字），与前端顶部工具栏一体融合
	if procDwmSetWindowAttribute.Find() == nil {
		var lightMode uint32 = 0
		var captionColor uint32 = 0x00F8F7F6 // COLORREF BGR for #F6F7F8
		var textColor uint32 = 0x001F1D1D    // COLORREF BGR for #1D1D1F
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&lightMode)), unsafe.Sizeof(lightMode))
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionColor)), unsafe.Sizeof(captionColor))
		_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaTextColor, uintptr(unsafe.Pointer(&textColor)), unsafe.Sizeof(textColor))
	}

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
