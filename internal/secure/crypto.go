// Package secure 提供渠道配置的对称加密。
//
// 密钥从会话密钥派生（见 main 的 session_key），不单独存一份 ——
// 少一个需要备份的秘密，就少一种「备份丢了密钥解不开」的事故。
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// DeriveKey 把任意口令派生成 32 字节 AES-256 密钥。
// 加固定前缀做域分离：会话签名和渠道加密即使同源也不会互相影响。
func DeriveKey(secret string) []byte {
	return DeriveKeyFor("medcare-channel", secret)
}

// DeriveKeyFor 按用途派生密钥。
//
// 同一个 session_key 派生出的不同用途密钥互不通用：拿到渠道配置的密文
// 也没法用它去解 App 接入密钥。加新用途时给它一个新 scope 就行。
func DeriveKeyFor(scope, secret string) []byte {
	sum := sha256.Sum256([]byte(scope + ":" + secret))
	return sum[:]
}

// AppKeyKey 是 App 接入密钥「可查看」功能的加密密钥。
//
// 为什么 App 密钥要可解密：设置页需要能再次显示完整密钥（用户换手机、
// 重装 App 时不必重新生成）。为了不让数据库本身泄露可用密钥，
// 库里存的是 AES-GCM 密文，密钥从 session_key 派生。
func AppKeyKey(secret string) []byte {
	return DeriveKeyFor("medcare-appkey", secret)
}

// Encrypt 返回 base64(nonce || ciphertext)。
func Encrypt(key []byte, plain string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("密钥长度必须为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("初始化加密器失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 失败: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("生成随机数失败: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt 解开 Encrypt 的产物。
func Decrypt(key []byte, encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errors.New("密钥长度必须为 32 字节")
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("密文格式错误: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("初始化加密器失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("初始化 GCM 失败: %w", err)
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("密文长度不足")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("解密失败（密钥可能已变更）: %w", err)
	}
	return string(plain), nil
}
