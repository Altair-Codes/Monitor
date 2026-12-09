//go:build darwin

package config

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	darwinKeychainService = "com.multiservermonitor.vault"
	darwinKeychainLabel   = "Multi-Server Monitor Credential Vault"
	keychainRefPrefix     = "keychain-v1:"
	rawKeyPrefix          = "raw-v1:"
)

var (
	darwinFindGenericPassword = func(args ...string) ([]byte, error) {
		cmdArgs := append([]string{"find-generic-password"}, args...)
		return exec.Command("/usr/bin/security", cmdArgs...).Output()
	}

	darwinAddGenericPassword = func(account, encoded string) error {
		cmd := exec.Command("/usr/bin/security", "add-generic-password",
			"-U",
			"-a", account,
			"-s", darwinKeychainService,
			"-l", darwinKeychainLabel,
			"-w", encoded,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("写入 macOS 钥匙串失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
)

func shouldUseDarwinKeychain() bool {
	if os.Getenv("MONITOR_VAULT_DISABLE_KEYCHAIN") == "1" {
		return false
	}
	// Go 单元测试运行期间不向开发者本机登录钥匙串写入临时测试条目
	if flag.Lookup("test.v") != nil {
		return false
	}
	return true
}

func keychainAccountForDir(absDir string) string {
	sum := sha256.Sum256([]byte(absDir))
	return "vault-" + hex.EncodeToString(sum[:8])
}

func decodeDarwinKeychainSecret(raw []byte) ([]byte, error) {
	b64 := strings.TrimSpace(string(raw))
	key, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(key) != vaultKeyLen {
		return nil, errors.New("钥匙串主密钥格式非法")
	}
	return key, nil
}

func readDarwinKeychain(account string) ([]byte, error) {
	out, primaryErr := darwinFindGenericPassword(
		"-a", account,
		"-s", darwinKeychainService,
		"-w",
	)
	if primaryErr == nil {
		return decodeDarwinKeychainSecret(out)
	}

	// 热更新或服务标识演进后，旧版 Keychain 条目可能挂在历史服务名下；按固定账号与中性标签做兼容查找，不硬编码历史标识
	legacyOut, legacyErr := darwinFindGenericPassword(
		"-a", account,
		"-l", darwinKeychainLabel,
		"-w",
	)
	if legacyErr != nil {
		return nil, fmt.Errorf("%w (按标签兼容查找亦失败: %v)", primaryErr, legacyErr)
	}

	key, decErr := decodeDarwinKeychainSecret(legacyOut)
	if decErr != nil {
		return nil, decErr
	}

	// 将读取到的历史主密钥平滑复制写入当前 service，后续启动可直接命中主 service
	if migrateErr := writeDarwinKeychain(account, key); migrateErr != nil {
		log.Printf("提示: 已兼容读取旧版钥匙串主密钥，但迁移写入新服务名失败: %v", migrateErr)
	}
	return key, nil
}

func writeDarwinKeychain(account string, key []byte) error {
	encoded := base64.StdEncoding.EncodeToString(key)
	return darwinAddGenericPassword(account, encoded)
}

func loadOrCreatePlatformMasterKey(absDir string) ([]byte, error) {
	keyPath := filepath.Join(absDir, vaultKeyFileName)
	if rawBytes, err := os.ReadFile(keyPath); err == nil {
		txt := strings.TrimSpace(string(rawBytes))
		if strings.HasPrefix(txt, keychainRefPrefix) {
			account := strings.TrimSpace(strings.TrimPrefix(txt, keychainRefPrefix))
			key, kcErr := readDarwinKeychain(account)
			if kcErr != nil {
				return nil, fmt.Errorf("无法从 macOS 钥匙串读取主密钥 (%s): %w", account, kcErr)
			}
			return key, nil
		}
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

	if shouldUseDarwinKeychain() {
		account := keychainAccountForDir(absDir)
		if kcErr := writeDarwinKeychain(account, masterKey); kcErr == nil {
			if writeErr := writeKeyFileAtomic(keyPath, []byte(keychainRefPrefix+account)); writeErr != nil {
				return nil, writeErr
			}
			return masterKey, nil
		} else {
			log.Printf("提示: 无法访问 macOS 登录钥匙串，自动回退为 0600 权限本地密钥文件 (%v)", kcErr)
		}
	}

	content := []byte(rawKeyPrefix + base64.StdEncoding.EncodeToString(masterKey))
	if err := writeKeyFileAtomic(keyPath, content); err != nil {
		return nil, err
	}
	return masterKey, nil
}
