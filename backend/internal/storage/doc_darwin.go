//go:build darwin

package storage

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func extractLegacyDocPreview(fileName string, data []byte) (*OfficePreviewResult, error) {
	if _, err := exec.LookPath("textutil"); err != nil {
		return nil, fmt.Errorf("当前环境不支持解析旧版二进制 Word (.doc)，请下载到本地查看")
	}

	tmpDir, err := os.MkdirTemp("", "monitor-doc-preview-*")
	if err != nil {
		return nil, fmt.Errorf("创建临时预览目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "source.doc")
	if err := os.WriteFile(inPath, data, 0600); err != nil {
		return nil, fmt.Errorf("写入临时文档失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "textutil", "-convert", "html", "-noload", "-nostore", "-stdout", "--", inPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// 退回纯文本模式再试一次
		txtCmd := exec.CommandContext(ctx, "textutil", "-convert", "txt", "-stdout", "--", inPath)
		var txtOut bytes.Buffer
		txtCmd.Stdout = &txtOut
		if txtErr := txtCmd.Run(); txtErr == nil && len(bytes.TrimSpace(txtOut.Bytes())) > 0 {
			return buildPlainParagraphPreview("Word 文档 (.doc)", txtOut.String()), nil
		}
		return nil, fmt.Errorf("解析 .doc 文档失败: %v", err)
	}

	res := parseHTMLAsWordBlocks("Word 文档 (.doc)", stdout.Bytes())
	if len(res.Blocks) == 0 {
		txtCmd := exec.CommandContext(ctx, "textutil", "-convert", "txt", "-stdout", "--", inPath)
		var txtOut bytes.Buffer
		txtCmd.Stdout = &txtOut
		if txtErr := txtCmd.Run(); txtErr == nil && len(bytes.TrimSpace(txtOut.Bytes())) > 0 {
			return buildPlainParagraphPreview("Word 文档 (.doc)", txtOut.String()), nil
		}
	}
	if len(res.Blocks) == 0 {
		res.Notice = fmt.Sprintf("文档 %s 未提取到可展示的正文内容，如含复杂图形或批注请下载查看", fileName)
	}
	return res, nil
}
