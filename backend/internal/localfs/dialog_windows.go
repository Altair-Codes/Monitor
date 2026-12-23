//go:build windows

package localfs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// PickResult 描述原生保存/目录选择弹窗的结果
type PickResult struct {
	Cancelled bool   `json:"cancelled"`
	Path      string `json:"path,omitempty"`
}

// ErrPickerUnsupported 当当前运行环境无法调起原生弹窗时返回
var ErrPickerUnsupported = errors.New("当前系统不支持原生文件选择对话框")

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidFileSaveDialog = guid{0xC0B4E2F3, 0xBA21, 0x4773, [8]byte{0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}}
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileDialog      = guid{0x42F85136, 0xDB7E, 0x439C, [8]byte{0x85, 0xF1, 0xE4, 0x07, 0x5D, 0x13, 0x5F, 0xC8}}
	iidIShellItem       = guid{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	clsctxInprocServer      = 0x1

	fosOverwritePrompt = 0x00000002
	fosPickFolders     = 0x00000020
	fosForceFileSystem = 0x00000040
	fosPathMustExist   = 0x00000800

	sigdnFileSysPath = 0x80058000

	hrErrorCancelled = 0x800704C7
	sOK              = 0
	sFalse           = 1
)

var (
	ole32DLL   = syscall.NewLazyDLL("ole32.dll")
	shell32DLL = syscall.NewLazyDLL("shell32.dll")
	user32DLL  = syscall.NewLazyDLL("user32.dll")

	procCoInitializeEx             = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize             = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance           = ole32DLL.NewProc("CoCreateInstance")
	procCoTaskMemFree              = ole32DLL.NewProc("CoTaskMemFree")
	procSHCreateItemFromParsingNm  = shell32DLL.NewProc("SHCreateItemFromParsingName")
	procGetForegroundWindow        = user32DLL.NewProc("GetForegroundWindow")
)

type comObject struct {
	vtbl *uintptr
}

func (o *comObject) slot(index uintptr) uintptr {
	ptr := unsafe.Pointer(uintptr(unsafe.Pointer(o.vtbl)) + index*unsafe.Sizeof(uintptr(0)))
	return *(*uintptr)(ptr)
}

func (o *comObject) release() {
	if o == nil {
		return
	}
	_, _, _ = syscall.SyscallN(o.slot(2), uintptr(unsafe.Pointer(o)))
}

func setDialogInitialFolder(dlg *comObject, initialDir string) {
	if strings.TrimSpace(initialDir) == "" {
		return
	}
	dirPtr, err := syscall.UTF16PtrFromString(initialDir)
	if err != nil {
		return
	}
	var folderItem *comObject
	hr, _, _ := procSHCreateItemFromParsingNm.Call(
		uintptr(unsafe.Pointer(dirPtr)),
		0,
		uintptr(unsafe.Pointer(&iidIShellItem)),
		uintptr(unsafe.Pointer(&folderItem)),
	)
	if uint32(hr) != sOK || folderItem == nil {
		return
	}
	defer folderItem.release()
	_, _, _ = syscall.SyscallN(dlg.slot(12), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(folderItem)))
}

func readShellItemPath(item *comObject) (string, error) {
	if item == nil {
		return "", errors.New("未返回有效文件项")
	}
	var psz *uint16
	hr, _, _ := syscall.SyscallN(item.slot(5), uintptr(unsafe.Pointer(item)), sigdnFileSysPath, uintptr(unsafe.Pointer(&psz)))
	if uint32(hr) != sOK || psz == nil {
		return "", fmt.Errorf("读取选择路径失败 (0x%08x)", uint32(hr))
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(psz)))

	// 将以 NUL 结尾的 UTF-16 指针转为 Go 字符串
	const maxPathRunes = 32768
	slice := unsafe.Slice(psz, maxPathRunes)
	n := 0
	for n < maxPathRunes && slice[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(slice[:n]), nil
}

func runWinFileDialog(hwnd uintptr, clsid *guid, title, okLabel, fileName, initialDir string, extraFlags uint32) (PickResult, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hrInit, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	initCode := uint32(hrInit)
	if initCode == sOK || initCode == sFalse {
		defer procCoUninitialize.Call()
	}

	var dlg *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(clsid)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileDialog)),
		uintptr(unsafe.Pointer(&dlg)),
	)
	if uint32(hr) != sOK || dlg == nil {
		return PickResult{}, fmt.Errorf("创建 Windows 文件对话框失败 (0x%08x)", uint32(hr))
	}
	defer dlg.release()

	var opts uint32
	_, _, _ = syscall.SyscallN(dlg.slot(10), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&opts)))
	opts |= extraFlags | fosForceFileSystem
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

	setDialogInitialFolder(dlg, initialDir)

	hrShow, _, _ := syscall.SyscallN(dlg.slot(3), uintptr(unsafe.Pointer(dlg)), hwnd)
	showCode := uint32(hrShow)
	if showCode == hrErrorCancelled {
		return PickResult{Cancelled: true}, nil
	}
	if showCode != sOK {
		return PickResult{}, fmt.Errorf("显示文件对话框失败 (0x%08x)", showCode)
	}

	var resultItem *comObject
	hrRes, _, _ := syscall.SyscallN(dlg.slot(20), uintptr(unsafe.Pointer(dlg)), uintptr(unsafe.Pointer(&resultItem)))
	if uint32(hrRes) != sOK || resultItem == nil {
		return PickResult{}, fmt.Errorf("获取选择结果失败 (0x%08x)", uint32(hrRes))
	}
	defer resultItem.release()

	selectedPath, err := readShellItemPath(resultItem)
	if err != nil {
		return PickResult{}, err
	}
	if strings.TrimSpace(selectedPath) == "" {
		return PickResult{Cancelled: true}, nil
	}
	return PickResult{Cancelled: false, Path: filepath.Clean(selectedPath)}, nil
}

func resolveOwnerHWND(hwnd uintptr) uintptr {
	if hwnd != 0 {
		return hwnd
	}
	fg, _, _ := procGetForegroundWindow.Call()
	return fg
}

func resolveInitialDir(raw string) string {
	if strings.TrimSpace(raw) != "" {
		if expanded, err := ExpandPath(raw); err == nil && dirExists(expanded) {
			return expanded
		}
	}
	return SystemDownloadsDir()
}

// PickSavePathWithOwner 在指定父窗口上调起 Windows 原生「另存为」对话框
func PickSavePathWithOwner(hwnd uintptr, suggestedName, initialDir string) (PickResult, error) {
	safeName := SanitizeFileName(suggestedName)
	resolvedDir := resolveInitialDir(initialDir)
	return runWinFileDialog(
		resolveOwnerHWND(hwnd),
		&clsidFileSaveDialog,
		"选择保存位置",
		"保存",
		safeName,
		resolvedDir,
		fosOverwritePrompt|fosPathMustExist,
	)
}

// PickDirectoryWithOwner 在指定父窗口上调起 Windows 原生「选择文件夹」对话框
func PickDirectoryWithOwner(hwnd uintptr, initialDir, prompt string) (PickResult, error) {
	title := strings.TrimSpace(prompt)
	if title == "" {
		title = "选择默认下载目录"
	}
	resolvedDir := resolveInitialDir(initialDir)
	return runWinFileDialog(
		resolveOwnerHWND(hwnd),
		&clsidFileOpenDialog,
		title,
		"选择此文件夹",
		"",
		resolvedDir,
		fosPickFolders|fosPathMustExist,
	)
}

// PickSavePath 调起 Windows 原生「另存为」对话框
func PickSavePath(suggestedName, initialDir string) (PickResult, error) {
	return PickSavePathWithOwner(0, suggestedName, initialDir)
}

// PickDirectory 调起 Windows 原生「选择文件夹」对话框
func PickDirectory(initialDir, prompt string) (PickResult, error) {
	return PickDirectoryWithOwner(0, initialDir, prompt)
}

// PickFiles Windows 端走 WebView2 原生文件选择框，此处仅保持跨平台签名一致
func PickFiles(initialDir, prompt string, multiple bool) ([]string, bool, error) {
	return nil, false, ErrPickerUnsupported
}

// RevealPath 在 Windows 资源管理器中定位文件或打开目录
func RevealPath(targetPath string) error {
	expanded, err := ExpandPath(targetPath)
	if err != nil {
		return err
	}
	if expanded == "" {
		return errors.New("目标路径不能为空")
	}
	info, err := os.Stat(expanded)
	if err != nil {
		return fmt.Errorf("目标路径不存在: %s", expanded)
	}
	if info.IsDir() {
		return exec.Command("explorer.exe", expanded).Start()
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: fmt.Sprintf(`explorer.exe /select,"%s"`, expanded),
	}
	return cmd.Start()
}
