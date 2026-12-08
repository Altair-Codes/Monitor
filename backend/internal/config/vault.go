package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

const (
	// CipherPrefix 标记本地持久化文件中使用 AES-256-GCM 加密的字段值
	CipherPrefix = "enc:v1:"
	// ExportEncAlgorithm 跨设备加密迁移包使用的算法标识
	ExportEncAlgorithm = "PBKDF2-SHA256-AES-256-GCM"
	// ExportEncIterations 跨设备导出包 PBKDF2 迭代次数
	ExportEncIterations = 150000

	vaultKeyFileName = ".vault.key"
	vaultKeyLen      = 32
	gcmNonceLen      = 12
)

// ExportEncryptionEnvelope 描述跨设备加密备份文件中的密文信封
type ExportEncryptionEnvelope struct {
	Algorithm  string `json:"algorithm"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// Vault 管理本地服务器凭据（user / password / privateKey / passphrase）的加解密
type Vault struct {
	masterKey []byte
}

// NewVaultForDir 为指定数据目录加载或初始化 256 位数据加密主密钥
func NewVaultForDir(dir string) (*Vault, error) {
	if envKey := strings.TrimSpace(os.Getenv("MONITOR_MASTER_KEY")); envKey != "" {
		sum := sha256.Sum256([]byte(envKey))
		return &Vault{masterKey: sum[:]}, nil
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = filepath.Clean(dir)
	}
	key, err := loadOrCreatePlatformMasterKey(absDir)
	if err != nil {
		return nil, err
	}
	if len(key) != vaultKeyLen {
		return nil, fmt.Errorf("主密钥长度异常: got %d, want %d", len(key), vaultKeyLen)
	}
	return &Vault{masterKey: key}, nil
}

// NewVaultWithKey 使用指定密钥构造 Vault（主要供单测或外部注入密钥使用）
func NewVaultWithKey(key []byte) (*Vault, error) {
	if len(key) != vaultKeyLen {
		return nil, fmt.Errorf("主密钥长度须为 %d 字节", vaultKeyLen)
	}
	copied := make([]byte, vaultKeyLen)
	copy(copied, key)
	return &Vault{masterKey: copied}, nil
}

func randomBytes(n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeKeyFileAtomic(keyPath string, content []byte) error {
	dir := filepath.Dir(keyPath)
	tmpFile, err := os.CreateTemp(dir, ".vault.key.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmpFile.Write(content); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, keyPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func encryptGCM(key []byte, plaintext []byte, aad []byte) ([]byte, []byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce, err := randomBytes(aead.NonceSize())
	if err != nil {
		return nil, nil, err
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, aad)
	return nonce, ciphertext, nil
}

func decryptGCM(key []byte, nonce, ciphertext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != aead.NonceSize() {
		return nil, errors.New("密文 Nonce 长度非法")
	}
	return aead.Open(nil, nonce, ciphertext, aad)
}

// EncryptField 使用 AES-256-GCM 加密单个非空字符串字段并输出 enc:v1:<base64>
func (v *Vault) EncryptField(fieldName, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if v == nil || len(v.masterKey) != vaultKeyLen {
		return "", errors.New("本地凭据保险库未初始化")
	}
	if strings.HasPrefix(plaintext, CipherPrefix) {
		// 若传入已加密字符串，先验密再返回，防止重复套壳加密
		if _, _, err := v.DecryptField(fieldName, plaintext); err == nil {
			return plaintext, nil
		}
	}
	aad := []byte("server-cred:" + fieldName)
	nonce, ciphertext, err := encryptGCM(v.masterKey, []byte(plaintext), aad)
	if err != nil {
		return "", err
	}
	payload := make([]byte, 0, len(nonce)+len(ciphertext))
	payload = append(payload, nonce...)
	payload = append(payload, ciphertext...)
	return CipherPrefix + base64.StdEncoding.EncodeToString(payload), nil
}

// DecryptField 解密持久化字段；若非密文格式则返回 wasPlaintext=true 以便启动时自动升级迁移
func (v *Vault) DecryptField(fieldName, stored string) (plaintext string, wasPlaintext bool, err error) {
	if stored == "" {
		return "", false, nil
	}
	if !strings.HasPrefix(stored, CipherPrefix) {
		return stored, true, nil
	}
	if v == nil || len(v.masterKey) != vaultKeyLen {
		return "", false, errors.New("本地凭据保险库未初始化，无法解密")
	}
	encoded := strings.TrimPrefix(stored, CipherPrefix)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false, fmt.Errorf("凭据字段 [%s] Base64 解码失败: %w", fieldName, err)
	}
	if len(raw) <= gcmNonceLen {
		return "", false, fmt.Errorf("凭据字段 [%s] 密文数据不完整", fieldName)
	}
	nonce := raw[:gcmNonceLen]
	ciphertext := raw[gcmNonceLen:]
	aad := []byte("server-cred:" + fieldName)
	plainBytes, err := decryptGCM(v.masterKey, nonce, ciphertext, aad)
	if err != nil {
		return "", false, fmt.Errorf("凭据字段 [%s] 解密校验失败（密钥不匹配或文件被篡改）: %w", fieldName, err)
	}
	return string(plainBytes), false, nil
}

// EncryptExportPayload 使用用户口令（PBKDF2-SHA256 + AES-256-GCM）加密跨设备迁移数据
func EncryptExportPayload(plaintext []byte, passphrase string) (*ExportEncryptionEnvelope, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("加密口令不能为空")
	}
	salt, err := randomBytes(16)
	if err != nil {
		return nil, err
	}
	key := pbkdf2.Key([]byte(passphrase), salt, ExportEncIterations, vaultKeyLen, sha256.New)
	nonce, ciphertext, err := encryptGCM(key, plaintext, []byte("monitor-export-v2"))
	if err != nil {
		return nil, err
	}
	return &ExportEncryptionEnvelope{
		Algorithm:  ExportEncAlgorithm,
		Iterations: ExportEncIterations,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}, nil
}

// DecryptExportPayload 使用传输口令解密跨设备迁移文件密文信封
func DecryptExportPayload(env *ExportEncryptionEnvelope, passphrase string) ([]byte, error) {
	if env == nil {
		return nil, errors.New("缺少加密信封参数")
	}
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("该备份文件已加密，请输入解密口令")
	}
	if env.Algorithm != "" && env.Algorithm != ExportEncAlgorithm {
		return nil, fmt.Errorf("不支持的备份加密算法: %s", env.Algorithm)
	}
	iterations := env.Iterations
	if iterations < 10000 || iterations > 2000000 {
		return nil, fmt.Errorf("非法的 PBKDF2 迭代次数: %d", iterations)
	}
	salt, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Salt))
	if err != nil || len(salt) < 8 {
		return nil, errors.New("加密信封盐值格式非法")
	}
	nonce, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Nonce))
	if err != nil || len(nonce) != gcmNonceLen {
		return nil, errors.New("加密信封 Nonce 格式非法")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Ciphertext))
	if err != nil || len(ciphertext) == 0 {
		return nil, errors.New("加密信封密文格式非法")
	}

	key := pbkdf2.Key([]byte(passphrase), salt, iterations, vaultKeyLen, sha256.New)
	plain, err := decryptGCM(key, nonce, ciphertext, []byte("monitor-export-v2"))
	if err != nil {
		return nil, errors.New("解密口令错误或备份文件已损坏")
	}
	return plain, nil
}
