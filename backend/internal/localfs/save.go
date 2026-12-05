package localfs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// SaveOptions 控制原子落盘的目标位置
type SaveOptions struct {
	SavePath string
	SaveDir  string
	FileName string
}

// SaveResult 描述写入本机磁盘后的真实文件结果
type SaveResult struct {
	SavedPath string `json:"savedPath"`
	Dir       string `json:"dir"`
	FileName  string `json:"fileName"`
	Size      int64  `json:"size"`
	SizeHuman string `json:"sizeHuman"`
}

// SanitizeFileName 清理潜在非法文件名字符，防止目录穿越和跨平台非法文件名
func SanitizeFileName(name string) string {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" {
		return "download.bin"
	}

	cleaned = strings.ReplaceAll(cleaned, "\x00", "")
	// 若传入了路径片段，仅取最后一层文件名
	cleaned = strings.ReplaceAll(cleaned, `\`, "/")
	if idx := strings.LastIndex(cleaned, "/"); idx >= 0 {
		cleaned = cleaned[idx+1:]
	}

	var b strings.Builder
	b.Grow(len(cleaned))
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

	out := strings.TrimSpace(b.String())
	out = strings.TrimRight(out, ". ")
	if out == "" || out == "." || out == ".." {
		return "download.bin"
	}
	return out
}

var compoundExtensions = []string{
	".tar.gz",
	".tar.bz2",
	".tar.xz",
	".tar.zst",
}

func splitStemAndExt(fileName string) (stem string, ext string) {
	lower := strings.ToLower(fileName)
	for _, cext := range compoundExtensions {
		if strings.HasSuffix(lower, cext) && len(fileName) > len(cext) {
			cut := len(fileName) - len(cext)
			return fileName[:cut], fileName[cut:]
		}
	}
	ext = filepath.Ext(fileName)
	if ext != "" && len(fileName) > len(ext) {
		return fileName[:len(fileName)-len(ext)], ext
	}
	return fileName, ""
}

// ResolveUniqueFilePath 在默认目录落盘时自动避让重名，生成 `name (1).ext`
func ResolveUniqueFilePath(dir, fileName string) string {
	safeName := SanitizeFileName(fileName)
	candidate := filepath.Join(dir, safeName)
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}

	stem, ext := splitStemAndExt(safeName)
	for i := 1; i <= 9999; i++ {
		nextName := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		nextPath := filepath.Join(dir, nextName)
		if _, err := os.Lstat(nextPath); errors.Is(err, os.ErrNotExist) {
			return nextPath
		}
	}
	return candidate
}

// AtomicSave 通过 `.part` 临时文件写入并 Sync 后原子重命名为最终文件
func AtomicSave(opts SaveOptions, writeFn func(w io.Writer) (int64, error)) (SaveResult, error) {
	if writeFn == nil {
		return SaveResult{}, errors.New("缺少写入回调函数")
	}

	var targetPath string
	var targetDir string

	if strings.TrimSpace(opts.SavePath) != "" {
		expanded, err := ExpandPath(opts.SavePath)
		if err != nil {
			return SaveResult{}, err
		}
		targetDir = filepath.Dir(expanded)
		if err := validateDirExists(targetDir); err != nil {
			return SaveResult{}, err
		}
		base := SanitizeFileName(filepath.Base(expanded))
		targetPath = filepath.Join(targetDir, base)
	} else if strings.TrimSpace(opts.SaveDir) != "" {
		expandedDir, err := ExpandPath(opts.SaveDir)
		if err != nil {
			return SaveResult{}, err
		}
		if err := validateDirExists(expandedDir); err != nil {
			return SaveResult{}, err
		}
		targetDir = expandedDir
		targetPath = ResolveUniqueFilePath(targetDir, opts.FileName)
	} else {
		return SaveResult{}, errors.New("未指定保存路径或默认下载目录")
	}

	tmpFile, err := os.CreateTemp(targetDir, ".monitor-dl-*.part")
	if err != nil {
		return SaveResult{}, fmt.Errorf("无法在目标目录创建临时文件 [%s]: %w", targetDir, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	written, writeErr := writeFn(tmpFile)
	if writeErr != nil {
		_ = tmpFile.Close()
		return SaveResult{}, writeErr
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return SaveResult{}, fmt.Errorf("刷新磁盘缓存失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return SaveResult{}, fmt.Errorf("关闭临时下载文件失败: %w", err)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return SaveResult{}, fmt.Errorf("保存最终文件失败: %w", err)
	}
	cleanup = false

	finalSize := written
	if info, statErr := os.Stat(targetPath); statErr == nil {
		finalSize = info.Size()
	}

	return SaveResult{
		SavedPath: targetPath,
		Dir:       targetDir,
		FileName:  filepath.Base(targetPath),
		Size:      finalSize,
		SizeHuman: FormatSizeHuman(finalSize),
	}, nil
}

func validateDirExists(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("保存目录不存在: %s", dir)
		}
		return fmt.Errorf("无法访问保存目录 [%s]: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("保存位置不是有效的文件夹: %s", dir)
	}
	return nil
}

// FormatSizeHuman 将字节数格式化为可读大小字符串
func FormatSizeHuman(bytes int64) string {
	if bytes < 0 {
		bytes = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.2f KB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
