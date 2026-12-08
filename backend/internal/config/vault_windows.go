//go:build windows

package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	vaultCrypt32DLL  = syscall.NewLazyDLL("crypt32.dll")
	vaultKernel32DLL = syscall.NewLazyDLL("kernel32.dll")

	procCryptProtectData   = vaultCrypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotectData = vaultCrypt32DLL.NewProc("CryptUnprotectData")
	procLocalFree          = vaultKernel32DLL.NewProc("LocalFree")
)

const (
	dpapiPrefix            = "dpapi-v1:"
	cryptProtectUIForbidden = 0x1
)

var dpapiEntropy = []byte("MultiServerMonitor.Vault.v1")

type dpapiDataBlob struct {
	cbData uint32
	pbData *byte
}

func dpapiProtect(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("待保护密钥为空")
	}
	if procCryptProtectData.Find() != nil {
		return nil, errors.New("系统缺失 CryptProtectData 接口")
	}
	inBlob := dpapiDataBlob{
		cbData: uint32(len(plaintext)),
		pbData: &plaintext[0],
	}
	entropyBlob := dpapiDataBlob{
		cbData: uint32(len(dpapiEntropy)),
		pbData: &dpapiEntropy[0],
	}
	var outBlob dpapiDataBlob
	r1, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		uintptr(unsafe.Pointer(&entropyBlob)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(plaintext)
	runtime.KeepAlive(dpapiEntropy)
	if r1 == 0 {
		return nil, fmt.Errorf("Windows DPAPI 加密主密钥失败: %v", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))

	sealed := make([]byte, int(outBlob.cbData))
	copy(sealed, unsafe.Slice(outBlob.pbData, int(outBlob.cbData)))
	return sealed, nil
}

func dpapiUnprotect(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("DPAPI 密文为空")
	}
	if procCryptUnprotectData.Find() != nil {
		return nil, errors.New("系统缺失 CryptUnprotectData 接口")
	}
	inBlob := dpapiDataBlob{
		cbData: uint32(len(sealed)),
		pbData: &sealed[0],
	}
	entropyBlob := dpapiDataBlob{
		cbData: uint32(len(dpapiEntropy)),
		pbData: &dpapiEntropy[0],
	}
	var outBlob dpapiDataBlob
	r1, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		uintptr(unsafe.Pointer(&entropyBlob)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(sealed)
	runtime.KeepAlive(dpapiEntropy)
	if r1 == 0 {
		return nil, fmt.Errorf("Windows DPAPI 解密主密钥失败: %v", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))

	plain := make([]byte, int(outBlob.cbData))
	copy(plain, unsafe.Slice(outBlob.pbData, int(outBlob.cbData)))
	return plain, nil
}

func loadOrCreatePlatformMasterKey(absDir string) ([]byte, error) {
	keyPath := filepath.Join(absDir, vaultKeyFileName)
	if rawBytes, err := os.ReadFile(keyPath); err == nil {
		txt := strings.TrimSpace(string(rawBytes))
		if strings.HasPrefix(txt, dpapiPrefix) {
			blob, decErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(txt, dpapiPrefix))
			if decErr != nil {
				return nil, fmt.Errorf("解析 .vault.key 失败: %w", decErr)
			}
			return dpapiUnprotect(blob)
		}
		if strings.HasPrefix(txt, "raw-v1:") {
			return base64.StdEncoding.DecodeString(strings.TrimPrefix(txt, "raw-v1:"))
		}
		return nil, errors.New("未知的 .vault.key 格式")
	}

	masterKey, err := randomBytes(vaultKeyLen)
	if err != nil {
		return nil, err
	}
	sealed, err := dpapiProtect(masterKey)
	if err != nil {
		return nil, err
	}
	content := []byte(dpapiPrefix + base64.StdEncoding.EncodeToString(sealed))
	if err := writeKeyFileAtomic(keyPath, content); err != nil {
		return nil, fmt.Errorf("保存 DPAPI 密封密钥失败: %w", err)
	}
	return masterKey, nil
}
