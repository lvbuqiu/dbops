package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
)

// Encrypt 使用 AES-256-GCM 加密明文，返回 base64 编码的密文
// key: 任意长度的字符串，内部用 SHA-256 派生为 32 字节密钥
func Encrypt(plaintext string, key string) (string, error) {
	aesKey := sha256.Sum256([]byte(key))

	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return "", fmt.Errorf("创建 AES cipher 失败: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("创建 GCM 失败: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("生成 nonce 失败: %w", err)
	}

	// GCM 加密：nonce + ciphertext + tag
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt 解密 base64 编码的密文，返回明文
// 如果解密失败（可能是旧版明文数据），返回原始输入和 error
func Decrypt(encoded string, key string) (string, error) {
	aesKey := sha256.Sum256([]byte(key))

	ciphertext, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return encoded, fmt.Errorf("base64 解码失败")
	}

	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return encoded, fmt.Errorf("创建 AES cipher 失败: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return encoded, fmt.Errorf("创建 GCM 失败: %w", err)
	}

	if len(ciphertext) < gcm.NonceSize() {
		return encoded, fmt.Errorf("密文长度不足")
	}

	nonce := ciphertext[:gcm.NonceSize()]
	ciphertext = ciphertext[gcm.NonceSize():]

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return encoded, fmt.Errorf("解密失败（可能是旧版明文）")
	}

	return string(plaintext), nil
}
