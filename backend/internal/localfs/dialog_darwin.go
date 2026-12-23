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

const macPickFilesScript = `on run argv
	set initialDir to item 1 of argv
	set promptText to item 2 of argv
	set allowMultiple to (item 3 of argv) is "1"
	if promptText is "" then
		set promptText to "选择要上传的本地文件"
	end if
	try
		tell application "System Events" to activate
	end try
	set pickedItems to missing value
	if initialDir is not "" then
		try
			if allowMultiple then
				set pickedItems to choose file with prompt promptText default location (POSIX file initialDir) with multiple selections allowed
			else
				set pickedItems to {choose file with prompt promptText default location (POSIX file initialDir)}
			end if
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
		end try
	end if
	if pickedItems is missing value then
		try
			if allowMultiple then
				set pickedItems to choose file with prompt promptText with multiple selections allowed
			else
				set pickedItems to {choose file with prompt promptText}
			end if
		on error errMsg number errNum
			if errNum is -128 then
				return ""
			end if
			error errMsg number errNum
		end try
	end if
	set sep to (character id 30)
	set outPaths to {}
	repeat with anItem in pickedItems
		set end of outPaths to POSIX path of anItem
	end repeat
	set oldTIDs to AppleScript's text item delimiters
	set AppleScript's text item delimiters to sep
	set joinedText to outPaths as text
	set AppleScript's text item delimiters to oldTIDs
	return joinedText
end run
`

func parsePickedFilesOutput(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, "\x1e")
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		clean := filepath.Clean(trimmed)
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// PickFiles 调起 macOS 原生文件选择对话框（支持单选或多选），供旧版外壳兜底使用
func PickFiles(initialDir, prompt string, multiple bool) ([]string, bool, error) {
	resolvedDir := resolveInitialDir(initialDir)
	multiFlag := "0"
	if multiple {
		multiFlag = "1"
	}
	cmdArgs := []string{"-", resolvedDir, strings.TrimSpace(prompt), multiFlag}
	cmd := exec.Command("osascript", cmdArgs...)
	cmd.Stdin = strings.NewReader(macPickFilesScript)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errText := stderr.String()
		if strings.Contains(errText, "-128") || strings.Contains(strings.ToLower(errText), "cancel") {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("调起 macOS 文件选择对话框失败: %v (%s)", err, strings.TrimSpace(errText))
	}
	paths := parsePickedFilesOutput(stdout.String())
	if len(paths) == 0 {
		return nil, true, nil
	}
	return paths, false, nil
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
