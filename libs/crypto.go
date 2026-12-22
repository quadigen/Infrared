package libs

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
)

// CryptoLibrary exposes safe, commonly used cryptographic primitives.
type CryptoLibrary struct{}

// NewCryptoLibrary creates the cryptography library.
func NewCryptoLibrary() *CryptoLibrary {
	return &CryptoLibrary{}
}

// LuauMembers keeps familiar cryptographic acronyms intact in the Luau API.
func (library *CryptoLibrary) LuauMembers() map[string]any {
	return map[string]any{
		"sha256":                 library.SHA256,
		"sha512":                 library.SHA512,
		"hmacSHA256":             library.HMACSHA256,
		"constantTimeCompare":    library.ConstantTimeCompare,
		"randomBytes":            library.RandomBytes,
		"randomHex":              library.RandomHex,
		"aesGCMEncrypt":          library.AESGCMEncrypt,
		"aesGCMDecrypt":          library.AESGCMDecrypt,
		"generateEd25519KeyPair": library.GenerateEd25519KeyPair,
		"signEd25519":            library.SignEd25519,
		"verifyEd25519":          library.VerifyEd25519,
	}
}

// SHA256 returns the hexadecimal SHA-256 digest of data.
func (CryptoLibrary) SHA256(data string) string {
	digest := sha256.Sum256([]byte(data))
	return hex.EncodeToString(digest[:])
}

// SHA512 returns the hexadecimal SHA-512 digest of data.
func (CryptoLibrary) SHA512(data string) string {
	digest := sha512.Sum512([]byte(data))
	return hex.EncodeToString(digest[:])
}

// HMACSHA256 returns an HMAC-SHA-256 hexadecimal message authentication code.
func (CryptoLibrary) HMACSHA256(data, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

// ConstantTimeCompare compares two byte strings without data-dependent early exit.
func (CryptoLibrary) ConstantTimeCompare(first, second string) bool {
	return hmac.Equal([]byte(first), []byte(second))
}

// RandomBytes returns cryptographically secure random bytes as a binary string.
func (CryptoLibrary) RandomBytes(length int) (string, error) {
	if length < 1 || length > 1<<20 {
		return "", fmt.Errorf("crypto: random byte length must be between 1 and 1048576")
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(rand.Reader, data); err != nil {
		return "", fmt.Errorf("crypto: generate random bytes: %w", err)
	}
	return string(data), nil
}

// RandomHex returns cryptographically secure random bytes encoded as hexadecimal.
func (CryptoLibrary) RandomHex(byteLength int) (string, error) {
	data, err := (CryptoLibrary{}).RandomBytes(byteLength)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString([]byte(data)), nil
}

func newAESGCM(key string) (cipher.AEAD, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, fmt.Errorf("crypto: AES key must contain 16, 24, or 32 bytes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: create AES-GCM: %w", err)
	}
	return gcm, nil
}

// AESGCMEncrypt encrypts plaintext with AES-GCM and returns base64(nonce || ciphertext).
func (CryptoLibrary) AESGCMEncrypt(plaintext, key string) (string, error) {
	gcm, err := newAESGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: generate AES-GCM nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// AESGCMDecrypt decrypts base64(nonce || ciphertext) created by AESGCMEncrypt.
func (CryptoLibrary) AESGCMDecrypt(encoded, key string) (string, error) {
	gcm, err := newAESGCM(key)
	if err != nil {
		return "", err
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("crypto: decode AES-GCM payload: %w", err)
	}
	if len(payload) < gcm.NonceSize()+gcm.Overhead() {
		return "", fmt.Errorf("crypto: AES-GCM payload is too short")
	}
	nonce, ciphertext := payload[:gcm.NonceSize()], payload[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("crypto: AES-GCM authentication failed: %w", err)
	}
	return string(plaintext), nil
}

// GenerateEd25519KeyPair creates an Ed25519 key pair encoded as hexadecimal strings.
func (CryptoLibrary) GenerateEd25519KeyPair() (map[string]string, error) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("crypto: generate Ed25519 key pair: %w", err)
	}
	return map[string]string{
		"publicKey":  hex.EncodeToString(publicKey),
		"privateKey": hex.EncodeToString(privateKey),
	}, nil
}

// SignEd25519 signs a message using a hexadecimal Ed25519 private key.
func (CryptoLibrary) SignEd25519(message, privateKeyHex string) (string, error) {
	privateKey, err := hex.DecodeString(privateKeyHex)
	if err != nil {
		return "", fmt.Errorf("crypto: decode Ed25519 private key: %w", err)
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("crypto: Ed25519 private key must be %d bytes", ed25519.PrivateKeySize)
	}
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(message))
	return hex.EncodeToString(signature), nil
}

// VerifyEd25519 verifies a hexadecimal Ed25519 signature against a hexadecimal public key.
func (CryptoLibrary) VerifyEd25519(message, signatureHex, publicKeyHex string) (bool, error) {
	publicKey, err := hex.DecodeString(publicKeyHex)
	if err != nil {
		return false, fmt.Errorf("crypto: decode Ed25519 public key: %w", err)
	}
	signature, err := hex.DecodeString(signatureHex)
	if err != nil {
		return false, fmt.Errorf("crypto: decode Ed25519 signature: %w", err)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		return false, fmt.Errorf("crypto: Ed25519 public key must be %d bytes", ed25519.PublicKeySize)
	}
	if len(signature) != ed25519.SignatureSize {
		return false, fmt.Errorf("crypto: Ed25519 signature must be %d bytes", ed25519.SignatureSize)
	}
	return ed25519.Verify(ed25519.PublicKey(publicKey), []byte(message), signature), nil
}
