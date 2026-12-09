//go:build darwin

package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func stubDarwinKeychainOps(
	t *testing.T,
	findFn func(args ...string) ([]byte, error),
	addFn func(account, encoded string) error,
) {
	t.Helper()
	origFind := darwinFindGenericPassword
	origAdd := darwinAddGenericPassword
	darwinFindGenericPassword = findFn
	darwinAddGenericPassword = addFn
	t.Cleanup(func() {
		darwinFindGenericPassword = origFind
		darwinAddGenericPassword = origAdd
	})
}

func TestReadDarwinKeychainPrimaryHit(t *testing.T) {
	expectedKey := bytes.Repeat([]byte{0x42}, vaultKeyLen)
	encoded := base64.StdEncoding.EncodeToString(expectedKey)

	var findCalls [][]string
	addCalled := false
	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			findCalls = append(findCalls, args)
			return []byte(encoded + "\n"), nil
		},
		func(account, enc string) error {
			addCalled = true
			return nil
		},
	)

	got, err := readDarwinKeychain("vault-test1234")
	if err != nil {
		t.Fatalf("readDarwinKeychain 失败: %v", err)
	}
	if !bytes.Equal(got, expectedKey) {
		t.Fatalf("读取的密钥不一致")
	}
	if addCalled {
		t.Fatalf("主服务名命中时不应触发迁移写入")
	}
	wantCall := []string{"-a", "vault-test1234", "-s", darwinKeychainService, "-w"}
	if len(findCalls) != 1 || !reflect.DeepEqual(findCalls[0], wantCall) {
		t.Fatalf("查找参数不符: got=%v want=%v", findCalls, wantCall)
	}
}

func TestReadDarwinKeychainLegacyLabelFallbackAndMigrate(t *testing.T) {
	expectedKey := bytes.Repeat([]byte{0x7a}, vaultKeyLen)
	encoded := base64.StdEncoding.EncodeToString(expectedKey)

	var findCalls [][]string
	var migratedAccount, migratedSecret string
	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			findCalls = append(findCalls, args)
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "-s" {
					return nil, errors.New("exit status 44")
				}
				if args[i] == "-l" && args[i+1] == darwinKeychainLabel {
					return []byte(encoded + "\n"), nil
				}
			}
			return nil, errors.New("unexpected args")
		},
		func(account, enc string) error {
			migratedAccount = account
			migratedSecret = enc
			return nil
		},
	)

	got, err := readDarwinKeychain("vault-legacy99")
	if err != nil {
		t.Fatalf("兼容回退读取失败: %v", err)
	}
	if !bytes.Equal(got, expectedKey) {
		t.Fatalf("回退读取密钥与预期不一致")
	}
	if len(findCalls) != 2 {
		t.Fatalf("期望两次查找 (主 service + 兼容 label)，实际=%d", len(findCalls))
	}
	wantFallback := []string{"-a", "vault-legacy99", "-l", darwinKeychainLabel, "-w"}
	if !reflect.DeepEqual(findCalls[1], wantFallback) {
		t.Fatalf("回退查找参数不符: got=%v want=%v", findCalls[1], wantFallback)
	}
	if migratedAccount != "vault-legacy99" || migratedSecret != encoded {
		t.Fatalf("迁移写入参数不符: account=%s secretLen=%d", migratedAccount, len(migratedSecret))
	}
}

func TestReadDarwinKeychainMigrateErrorDoesNotBlockLoad(t *testing.T) {
	expectedKey := bytes.Repeat([]byte{0x1f}, vaultKeyLen)
	encoded := base64.StdEncoding.EncodeToString(expectedKey)

	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "-l" {
					return []byte(encoded), nil
				}
			}
			return nil, errors.New("exit status 44")
		},
		func(account, enc string) error {
			return errors.New("keychain locked")
		},
	)

	got, err := readDarwinKeychain("vault-locked")
	if err != nil {
		t.Fatalf("迁移失败不应阻断主密钥返回: %v", err)
	}
	if !bytes.Equal(got, expectedKey) {
		t.Fatalf("密钥不匹配")
	}
}

func TestReadDarwinKeychainBothMissAndInvalidSecret(t *testing.T) {
	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			return nil, errors.New("exit status 44")
		},
		func(account, enc string) error {
			return nil
		},
	)
	if _, err := readDarwinKeychain("vault-missing"); err == nil {
		t.Fatalf("主服务名与兼容标签均缺失时应报错")
	}

	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			return []byte("not-valid-base64!!!"), nil
		},
		func(account, enc string) error {
			return nil
		},
	)
	if _, err := readDarwinKeychain("vault-corrupt"); err == nil {
		t.Fatalf("非法密文应报错")
	}

	shortEncoded := base64.StdEncoding.EncodeToString([]byte("too-short"))
	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			return []byte(shortEncoded), nil
		},
		func(account, enc string) error {
			return nil
		},
	)
	if _, err := readDarwinKeychain("vault-short"); err == nil {
		t.Fatalf("非 32 字节主密钥应报错")
	}
}

func TestLoadOrCreatePlatformMasterKeyMigratesKeychainRef(t *testing.T) {
	dir := t.TempDir()
	expectedKey := bytes.Repeat([]byte{0x9c}, vaultKeyLen)
	encoded := base64.StdEncoding.EncodeToString(expectedKey)
	keyPath := filepath.Join(dir, vaultKeyFileName)
	if err := os.WriteFile(keyPath, []byte(keychainRefPrefix+"vault-c422b6d8289d0db0"), 0600); err != nil {
		t.Fatal(err)
	}

	migrated := false
	stubDarwinKeychainOps(
		t,
		func(args ...string) ([]byte, error) {
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "-l" {
					return []byte(encoded), nil
				}
			}
			return nil, errors.New("exit status 44")
		},
		func(account, enc string) error {
			if account == "vault-c422b6d8289d0db0" && enc == encoded {
				migrated = true
			}
			return nil
		},
	)

	got, err := loadOrCreatePlatformMasterKey(dir)
	if err != nil {
		t.Fatalf("loadOrCreatePlatformMasterKey 失败: %v", err)
	}
	if !bytes.Equal(got, expectedKey) {
		t.Fatalf("主密钥不一致")
	}
	if !migrated {
		t.Fatalf("期望自动迁移写入当前 service")
	}
}
