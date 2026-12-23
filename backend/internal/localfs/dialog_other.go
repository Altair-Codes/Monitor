//go:build !darwin && !windows

package localfs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PickResult 描述原生保存/目录选择弹窗的结果
type PickResult struct {
	Cancelled bool   `json:"cancelled"`
	Path      string `json:"path,omitempty"`
}

// ErrPickerUnsupported 当当前运行环境无法调起原生弹窗时返回
var ErrPickerUnsupported = errors.New("当前系统环境无法调起图形文件选择弹窗，请手动输入或配置默认下载目录")

func resolveInitialDir(raw string) string {
	if strings.TrimSpace(raw) != "" {
		if expanded, err := ExpandPath(raw); err == nil && dirExists(expanded) {
			return expanded
		}
	}
	return SystemDownloadsDir()
}

// PickSavePath 尝试调用 zenity / kdialog 弹出保存框
func PickSavePath(suggestedName, initialDir string) (PickResult, error) {
	safeName := SanitizeFileName(suggestedName)
	resolvedDir := resolveInitialDir(initialDir)
	defaultPath := filepath.Join(resolvedDir, safeName)

	if _, err := exec.LookPath("zenity"); err == nil {
		cmd := exec.Command("zenity", "--file-selection", "--save", "--confirm-overwrite", "--filename="+defaultPath)
		out, runErr := cmd.Output()
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
				return PickResult{Cancelled: true}, nil
			}
			return PickResult{}, fmt.Errorf("zenity 对话框异常: %w", runErr)
		}
		picked := strings.TrimSpace(string(out))
		if picked == "" {
			return PickResult{Cancelled: true}, nil
		}
		return PickResult{Path: filepath.Clean(picked)}, nil
	}

	if _, err := exec.LookPath("kdialog"); err == nil {
		cmd := exec.Command("kdialog", "--getsavefilename", defaultPath)
		out, runErr := cmd.Output()
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
				return PickResult{Cancelled: true}, nil
			}
			return PickResult{}, fmt.Errorf("kdialog 对话框异常: %w", runErr)
		}
		picked := strings.TrimSpace(string(out))
		if picked == "" {
			return PickResult{Cancelled: true}, nil
		}
		return PickResult{Path: filepath.Clean(picked)}, nil
	}

	return PickResult{}, ErrPickerUnsupported
}

// PickDirectory 尝试调用 zenity / kdialog 弹出文件夹选择框
func PickDirectory(initialDir, prompt string) (PickResult, error) {
	resolvedDir := resolveInitialDir(initialDir)
	title := strings.TrimSpace(prompt)
	if title == "" {
		title = "选择默认下载目录"
	}

	if _, err := exec.LookPath("zenity"); err == nil {
		cmd := exec.Command("zenity", "--file-selection", "--directory", "--title="+title, "--filename="+resolvedDir+"/")
		out, runErr := cmd.Output()
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
				return PickResult{Cancelled: true}, nil
			}
			return PickResult{}, fmt.Errorf("zenity 目录对话框异常: %w", runErr)
		}
		picked := strings.TrimSpace(string(out))
		if picked == "" {
			return PickResult{Cancelled: true}, nil
		}
		return PickResult{Path: filepath.Clean(picked)}, nil
	}

	if _, err := exec.LookPath("kdialog"); err == nil {
		cmd := exec.Command("kdialog", "--getexistingdirectory", resolvedDir, "--title", title)
		out, runErr := cmd.Output()
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
				return PickResult{Cancelled: true}, nil
			}
			return PickResult{}, fmt.Errorf("kdialog 目录对话框异常: %w", runErr)
		}
		picked := strings.TrimSpace(string(out))
		if picked == "" {
			return PickResult{Cancelled: true}, nil
		}
		return PickResult{Path: filepath.Clean(picked)}, nil
	}

	return PickResult{}, ErrPickerUnsupported
}

// PickFiles 非 macOS 平台走浏览器/WebView 原生文件选择框，此处仅保持跨平台签名一致
func PickFiles(initialDir, prompt string, multiple bool) ([]string, bool, error) {
	return nil, false, ErrPickerUnsupported
}

// RevealPath 打开所在目录
func RevealPath(targetPath string) error {
	expanded, err := ExpandPath(targetPath)
	if err != nil {
		return err
	}
	info, err := os.Stat(expanded)
	if err != nil {
		return fmt.Errorf("目标路径不存在: %s", expanded)
	}
	dir := expanded
	if !info.IsDir() {
		dir = filepath.Dir(expanded)
	}
	return exec.Command("xdg-open", dir).Start()
}
