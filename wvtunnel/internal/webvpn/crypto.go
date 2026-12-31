package webvpn

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"fmt"
)

const (
	PasswordKey = "wrdvpnisawesome!"
	TargetKey   = "wrdvpnisthebest!"
)

func encryptWithKey(text, key string) (string, error) {
	if len(key) != aes.BlockSize {
		return "", fmt.Errorf("密钥长度必须为 %d", aes.BlockSize)
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", err
	}
	plain := []byte(text)
	ciphertext := make([]byte, len(plain))
	// Go's CFB implementation uses full-block (128-bit) segments, matching
	// Java's AES/CFB/NoPadding and the WebVPN browser extension.
	stream := cipher.NewCFBEncrypter(block, []byte(key))
	stream.XORKeyStream(ciphertext, plain)
	return hex.EncodeToString([]byte(key)) + hex.EncodeToString(ciphertext), nil
}

func EncryptPassword(password string) (string, error) {
	return encryptWithKey(password, PasswordKey)
}

// EncryptTarget returns the host part used in WebVPN gateway URLs such as
// /http-18443/<encoded-host>/....
func EncryptTarget(host string) (string, error) {
	return encryptWithKey(host, TargetKey)
}
