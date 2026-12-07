//go:build !darwin

package storage

import "fmt"

func extractLegacyDocPreview(_ string, _ []byte) (*OfficePreviewResult, error) {
	return nil, fmt.Errorf("当前系统暂不支持直接解析旧版二进制 Word (.doc)，建议使用 .docx 或点击「下载到本地」查看")
}
