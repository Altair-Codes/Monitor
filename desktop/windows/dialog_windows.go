//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

type winPickResult struct {
	Cancelled bool   `json:"cancelled"`
	Path      string `json:"path,omitempty"`
}

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	winCLSIDFileSaveDialog = winGUID{0xC0B4E2F3, 0xBA21, 0x4773, [8]byte{0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}}
	winCLSIDFileOpenDialog = winGUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	winIIDIFileDialog      = winGUID{0x42F85136, 0xDB7E, 0x439C, [8]byte{0x85, 0xF1, 0xE4, 0x07, 0x5D, 0x13, 0x5F, 0xC8}}
	winIIDIShellItem       = winGUID{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	winCoinitApartmentThreaded = 0x2
	winCoinitDisableOLE1DDE    = 0x4
	winClsctxInprocServer      = 0x1

	winFosOverwritePrompt = 0x00000002
	winFosPickFolders     = 0x00000020
	winFosForceFileSystem = 0x00000040
	winFosPathMustExist   = 0x00000800

	winSigdnFileSysPath = 0x80058000
	winHrErrorCancelled = 0x800704C7
	winSOK              = 0
	winSFalse           = 1
)

var (
	winOle32DLL   = syscall.NewLazyDLL("ole32.dll")
	winShell32DLL = syscall.NewLazyDLL("shell32.dll")

	winProcCoInitializeEx            = winOle32DLL.NewProc("CoInitializeEx")
	winProcCoUninitialize            = winOle32DLL.NewProc("CoUninitialize")
	winProcCoCreateInstance          = winOle32DLL.NewProc("CoCreateInstance")
	winProcCoTaskMemFree             = winOle32DLL.NewProc("CoTaskMemFree")
	winProcSHCreateItemFromParsingNm = winShell32DLL.NewProc("SHCreateItemFromParsingName")
)

type winCOMObject struct {
	vtbl *uintptr
}

func (o *winCOMObject) slot(index uintptr) uintptr {
	ptr := unsafe.Pointer(uintptr(unsafe.Pointer(o.vtbl)) + index*unsafe.Sizeof(uintptr(0)))
	return *(*uintptr)(ptr)
}

func (o *winCOMObject) release() {
	if o == nil {
		return
	}
	_, _, _ = syscall.SyscallN(o.slot(2), uintptr(unsafe.Pointer(o)))
}

func winSanitizeFileName(name string) string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(name, "\x00", ""))
	cleaned = strings.ReplaceAll(cleaned, `\`, "/")
	if idx := strings.LastIndex(cleaned, "/"); idx >= 0 {
		cleaned = cleaned[idx+1:]
	}
	var b strings.Builder
	for _, r := range cleaned {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if out == "" || out == "." || out == ".." {
		return "download.bin"
	}
	return out
}

func winResolveInitialDir(raw string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
			return filepath.Clean(trimmed)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		downloads := filepath.Join(home, "Downloads")
		if info, statErr := os.Stat(downloads); statErr == nil && info.IsDir() {
			return downloads
		}
		return home
	}
	return ""
}

func setWinDialogInitialFolder(dlg *winCOMObject, initialDir string) {
	if strings.TrimSpace(initialDir) == "" {
		return
	}
	dirPtr, err := syscall.UTF16PtrFromString(initialDir)
	if err != nil {
		return
	}
	var folderItem *winCOMObject
	hr, _, _ := winProcSHCreateItemFromParsingNm.Call(
		uintptr(unsafe.Pointer(dirPtr)),
		0,
		uintptr(unsafe.Pointer(&winIIDIShellItem)),
		uintptr(unsafe.Pointer(&folderItem)),
	)
	if uint32(hr) != winSOK || folderItem == nil {
		return
	}
	defer folderItem.release()
	_, _, _ = syscall.SyscallN(dlg.slot(12), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(folderItem)))
}

func readWinShellItemPath(item *winCOMObject) (string, error) {
	if item == nil {
		return "", errors.New("未返回有效文件项")
	}
	var psz *uint16
	hr, _, _ := winProcSHCreateItemFromParsingNmErrorCheck(item, &psz)
	if uint32(hr) != winSOK || psz == nil {
		return "", fmt.Errorf("读取选择路径失败 (0x%08x)", uint32(hr))
	}
	defer winProcCoTaskMemFree.Call(uintptr(unsafe.Pointer(psz)))

	const maxRunes = 32768
	slice := unsafe.Slice(psz, maxRunes)
	n := 0
	for n < maxRunes && slice[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(slice[:n]), nil
}

func winProcSHCreateItemFromParsingNmErrorCheck(item *winCOMObject, psz **uint16) (uintptr, uintptr, syscall.Errno) {
	return syscall.SyscallN(item.slot(5), uintptr(unsafe.Pointer(item)), winSigdnFileSysPath, uintptr(unsafe.Pointer(psz)))
}

func runWinCOMFileDialog(hwnd uintptr, clsid *winGUID, title, okLabel, fileName, initialDir string, extraFlags uint32) (winPickResult, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := winProcCoInitializeEx.Call(0, winCoinitApartmentThreaded|winCoinitDisableOLE1DDE)
	initCode := uint32(hrInit)
	if initCode == winSOK || initCode == winSFalse {
		defer winProcCoUninitialize.Call()
	}

	var dlg *winCOMObject
	hr, _, _ := winProcCoCreateInstance.Call(
		uintptr(unsafe.Pointer(clsid)),
		0,
		winClsctxInprocServer,
		uintptr(unsafe.Pointer(&winIIDIFileDialog)),
		uintptr(unsafe.Pointer(&dlg)),
	)
	if uint32(hr) != winSOK || dlg == nil {
		return winPickResult{}, fmt.Errorf("创建 Windows 文件对话框失败 (0x%08x)", uint32(hr))
	}
	defer dlg.release()

	var opts uint32
	_, _, _ = syscall.SyscallN(dlg.slot(10), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&opts)))
	opts |= extraFlags | winFosForceFileSystem
	_, _, _ = syscall.SyscallN(dlg.slot(9), uintptr(unsafe.Pointer(dlg)), uintptr(opts))

	if strings.TrimSpace(title) != "" {
		if titlePtr, err := syscall.UTF16PtrFromString(title); err == nil {
			_, _, _ = syscall.SyscallN(dlg.slot(17), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(titlePtr)))
		}
	}
	if strings.TrimSpace(okLabel) != "" {
		if okPtr, err := syscall.UTF16PtrFromString(okLabel); err == nil {
			_, _, _ = syscall.SyscallN(dlg.slot(18), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(okPtr)))
		}
	}
	if strings.TrimSpace(fileName) != "" {
		if namePtr, err := syscall.UTF16PtrFromString(fileName); err == nil {
			_, _, _ = syscall.SyscallN(dlg.slot(15), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(namePtr)))
		}
	}

	setWinDialogInitialFolder(dlg, initialDir)

	hrShow, _, _ := syscall.SyscallN(dlg.slot(3), uintptr(unsafe.Pointer(dlg)), hwnd)
	showCode := uint32(hrShow)
	if showCode == winHrErrorCancelled {
		return winPickResult{Cancelled: true}, nil
	}
	if showCode != winSOK {
		return winPickResult{}, fmt.Errorf("显示文件对话框失败 (0x%08x)", showCode)
	}

	var resultItem *winCOMObject
	hrRes, _, _ := syscall.SyscallN(dlg.slot(20), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&resultItem)))
	if uint32(hrRes) != winSOK || resultItem == nil {
		return winPickResult{}, fmt.Errorf("获取选择结果失败 (0x%08x)", uint32(hrRes))
	}
	defer resultItem.release()

	selectedPath, err := readWinShellItemPath(resultItem)
	if err != nil {
		return winPickResult{}, err
	}
	if strings.TrimSpace(selectedPath) == "" {
		return winPickResult{Cancelled: true}, nil
	}
	return winPickResult{Cancelled: false, Path: filepath.Clean(selectedPath)}, nil
}

func winPickSavePath(hwnd uintptr, suggestedName, initialDir string) (winPickResult, error) {
	return runWinCOMFileDialog(
		hwnd,
		&winCLSIDFileSaveDialog,
		"选择保存位置",
		"保存",
		winSanitizeFileName(suggestedName),
		winResolveInitialDir(initialDir),
		winFosOverwritePrompt|winFosPathMustExist,
	)
}

func winPickDirectory(hwnd uintptr, initialDir, prompt string) (winPickResult, error) {
	title := strings.TrimSpace(prompt)
	if title == "" {
		title = "选择默认下载目录"
	}
	return runWinCOMFileDialog(
		hwnd,
		&winCLSIDFileOpenDialog,
		title,
		"选择此文件夹",
		"",
		winResolveInitialDir(initialDir),
		winFosPickFolders|winFosPathMustExist,
	)
}

func winRevealPath(targetPath string) error {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return errors.New("目标路径不能为空")
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("目标路径不存在: %s", clean)
	}
	if info.IsDir() {
		return exec.Command("explorer.exe", clean).Start()
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: fmt.Sprintf(`explorer.exe /select,"%s"`, clean),
	}
	return cmd.Start()
}
