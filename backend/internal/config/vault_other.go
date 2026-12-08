//go:build !windows && !darwin

package config

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const rawKeyPrefix = "raw-v1:"

func loadOrCreatePlatformMasterKey(absDir string) ([]byte, error) {
	keyPath := filepath.Join(absDir, vaultKeyFileName)
	if rawBytes, err := os.ReadFile(keyPath); err == nil {
		txt := strings.TrimSpace(string(rawBytes))
		if strings.HasPrefix(txt, rawKeyPrefix) {
			key, decErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(txt, rawKeyPrefix))
			if decErr != nil || len(key) != vaultKeyLen {
				return nil, errors.New("本地 .vault.key 密钥解码失败")
			}
			return key, nil
		}
		return nil, errors.New("未知的 .vault.key 格式")
	}

	masterKey, err := randomBytes(vaultKeyLen)
	if err != nil {
		return nil, err
	}
	content := []byte(rawKeyPrefix + base64.StdEncoding.EncodeToString(masterKey))
	if err := writeKeyFileAtomic(keyPath, content); err != nil {
		return nil, err
	}
	return masterKey, nil
}
