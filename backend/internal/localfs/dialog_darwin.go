//go:build darwin

package localfs

import (
	"bytes"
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
var ErrPickerUnsupported = errors.New("当前系统不支持原生文件选择对话框")

const macSavePanelScript = `on run argv
	set suggestedName to item 1 of argv
	set initialDir to item 2 of argv
	try
		tell application "System Events" to activate
	end try
	set chosenFile to missing value
	if initialDir is not "" then
		try
			set chosenFile to choose file name with prompt "选择保存位置" default name suggestedName default location (POSIX file initialDir)
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
		end try
	end if
	if chosenFile is missing value then
		try
			set chosenFile to choose file name with prompt "选择保存位置" default name suggestedName
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
			error errMsg number errNum
		end try
	end if
	return POSIX path of chosenFile
end run
`

const macPickDirScript = `on run argv
	set initialDir to item 1 of argv
	set promptText to item 2 of argv
	if promptText is "" then
		set promptText to "选择默认下载目录"
	end if
	try
		tell application "System Events" to activate
	end try
	set chosenFolder to missing value
	if initialDir is not "" then
		try
			set chosenFolder to choose folder with prompt promptText default location (POSIX file initialDir)
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
		end try
	end if
	if chosenFolder is missing value then
		try
			set chosenFolder to choose folder with prompt promptText
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
			error errMsg number errNum
		end try
	end if
	return POSIX path of chosenFolder
end run
`

func runAppleScript(script string, args ...string) (PickResult, error) {
	cmdArgs := append([]string{"-"}, args...)
	cmd := exec.Command("osascript", cmdArgs...)
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		errText := stderr.String()
		if strings.Contains(errText, "-128") || strings.Contains(strings.ToLower(errText), "cancel") {
			return PickResult{Cancelled: true}, nil
		}
		return PickResult{}, fmt.Errorf("调起 macOS 系统对话框失败: %v (%s)", err, strings.TrimSpace(errText))
	}

	picked := strings.TrimSpace(stdout.String())
	if picked == "" {
		return PickResult{Cancelled: true}, nil
	}
	return PickResult{Cancelled: false, Path: filepath.Clean(picked)}, nil
}

// PickSavePath 调起 macOS 原生保存文件对话框
func PickSavePath(suggestedName, initialDir string) (PickResult, error) {
	safeName := SanitizeFileName(suggestedName)
	resolvedDir := resolveInitialDir(initialDir)
	return runAppleScript(macSavePanelScript, safeName, resolvedDir)
}

// PickDirectory 调起 macOS 原生选择文件夹对话框
func PickDirectory(initialDir, prompt string) (PickResult, error) {
	resolvedDir := resolveInitialDir(initialDir)
	return runAppleScript(macPickDirScript, resolvedDir, strings.TrimSpace(prompt))
}

// RevealPath 在 macOS Finder 中定位并高亮文件或打开目录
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
		return exec.Command("open", expanded).Start()
	}
	return exec.Command("open", "-R", expanded).Start()
}

func resolveInitialDir(raw string) string {
	if strings.TrimSpace(raw) != "" {
		if expanded, err := ExpandPath(raw); err == nil && dirExists(expanded) {
			return expanded
		}
	}
	return SystemDownloadsDir()
}
