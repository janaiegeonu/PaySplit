package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidEncryptionKey = errors.New("invalid encryption key")
	ErrDecryptionFailed     = errors.New("decryption failed")
)

// Encryptor provides authenticated AES-256-GCM encryption.
type Encryptor struct {
	aead cipher.AEAD
}

// NewEncryptor creates an encryptor from a Base64-encoded
// 32-byte encryption key.
func NewEncryptor(encodedKey string) (*Encryptor, error) {
	key, err := base64.StdEncoding.DecodeString(
		strings.TrimSpace(encodedKey),
	)

	if err != nil || len(key) != 32 {
		return nil, ErrInvalidEncryptionKey
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidEncryptionKey
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to initialise encryption: %w", err)
	}

	return &Encryptor{
		aead: aead,
	}, nil
}

// Encrypt generates a fresh random nonce for every encryption.
func (e *Encryptor) Encrypt(
	plaintext []byte,
	associatedData []byte,
) ([]byte, error) {

	if e == nil || e.aead == nil {
		return nil, ErrInvalidEncryptionKey
	}

	nonce := make([]byte, e.aead.NonceSize())

	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("failed to generate encryption nonce: %w", err)
	}

	ciphertext := e.aead.Seal(
		nonce,
		nonce,
		plaintext,
		associatedData,
	)

	return ciphertext, nil
}

// Decrypt verifies ciphertext integrity and recovers plaintext.
func (e *Encryptor) Decrypt(
	ciphertext []byte,
	associatedData []byte,
) ([]byte, error) {

	if e == nil || e.aead == nil {
		return nil, ErrInvalidEncryptionKey
	}

	nonceSize := e.aead.NonceSize()

	if len(ciphertext) < nonceSize+e.aead.Overhead() {
		return nil, ErrDecryptionFailed
	}

	nonce := ciphertext[:nonceSize]
	encryptedData := ciphertext[nonceSize:]

	plaintext, err := e.aead.Open(
		nil,
		nonce,
		encryptedData,
		associatedData,
	)

	if err != nil {
		return nil, ErrDecryptionFailed
	}

	return plaintext, nil
}
