package security

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

func testEncryptor(t *testing.T) *Encryptor {
	t.Helper()

	key := bytes.Repeat([]byte{42}, 32)

	encodedKey := base64.StdEncoding.EncodeToString(key)

	encryptor, err := NewEncryptor(encodedKey)
	if err != nil {
		t.Fatalf("Failed to create encryptor: %v", err)
	}

	return encryptor
}

func TestEncryptionRoundTrip(t *testing.T) {
	encryptor := testEncryptor(t)

	plaintext := []byte("https://example.com/kyc/test#secret")
	aad := []byte("user-123:attempt-456")

	ciphertext, err := encryptor.Encrypt(plaintext, aad)
	if err != nil {
		t.Fatalf("Encryption failed: %v", err)
	}

	if bytes.Equal(ciphertext, plaintext) {
		t.Fatal("Ciphertext should differ from plaintext")
	}

	decrypted, err := encryptor.Decrypt(ciphertext, aad)
	if err != nil {
		t.Fatalf("Decryption failed: %v", err)
	}

	if !bytes.Equal(plaintext, decrypted) {
		t.Fatal("Decrypted value does not match original value")
	}
}

func TestEncryptionUsesRandomNonce(t *testing.T) {
	encryptor := testEncryptor(t)

	plaintext := []byte("same secret")
	aad := []byte("same context")

	first, err := encryptor.Encrypt(plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}

	second, err := encryptor.Encrypt(plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(first, second) {
		t.Fatal("Repeated encryption should produce different ciphertext")
	}
}

func TestRejectTamperedCiphertext(t *testing.T) {
	encryptor := testEncryptor(t)

	aad := []byte("user-123")

	ciphertext, err := encryptor.Encrypt(
		[]byte("secret"),
		aad,
	)
	if err != nil {
		t.Fatal(err)
	}

	ciphertext[len(ciphertext)-1] ^= 1

	_, err = encryptor.Decrypt(ciphertext, aad)

	if !errors.Is(err, ErrDecryptionFailed) {
		t.Fatal("Tampered ciphertext should be rejected")
	}
}

func TestRejectWrongAssociatedData(t *testing.T) {
	encryptor := testEncryptor(t)

	ciphertext, err := encryptor.Encrypt(
		[]byte("secret"),
		[]byte("user-123"),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = encryptor.Decrypt(
		ciphertext,
		[]byte("user-456"),
	)

	if !errors.Is(err, ErrDecryptionFailed) {
		t.Fatal("Incorrect associated data should be rejected")
	}
}

func TestRejectWrongEncryptionKey(t *testing.T) {
	first := testEncryptor(t)

	second, err := NewEncryptor(
		base64.StdEncoding.EncodeToString(
			bytes.Repeat([]byte{99}, 32),
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	ciphertext, err := first.Encrypt(
		[]byte("secret"),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = second.Decrypt(ciphertext, nil)

	if !errors.Is(err, ErrDecryptionFailed) {
		t.Fatal("Decryption with the wrong key should fail")
	}
}

func TestRejectInvalidEncryptionKey(t *testing.T) {
	keys := []string{
		"",
		"invalid-base64",
		base64.StdEncoding.EncodeToString(
			[]byte("too-short"),
		),
	}

	for _, key := range keys {
		_, err := NewEncryptor(key)

		if !errors.Is(err, ErrInvalidEncryptionKey) {
			t.Fatal("Invalid key should be rejected")
		}
	}
}
