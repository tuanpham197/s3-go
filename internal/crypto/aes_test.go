package crypto_test

import (
	"testing"

	"github.com/org/s3-video-manager/internal/crypto"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := make([]byte, 32) // all-zero key is fine for tests
	for i := range key {
		key[i] = byte(i)
	}

	plaintext := `{"bucket":"my-bucket","secret":"super-secret-value"}`

	ciphertext, err := crypto.Encrypt(key, plaintext)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ciphertext == plaintext {
		t.Fatal("ciphertext should differ from plaintext")
	}

	got, err := crypto.Decrypt(key, ciphertext)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != plaintext {
		t.Fatalf("roundtrip mismatch: want %q, got %q", plaintext, got)
	}
}

func TestDecrypt_WrongKey(t *testing.T) {
	key := make([]byte, 32)
	wrongKey := make([]byte, 32)
	for i := range wrongKey {
		wrongKey[i] = 0xFF
	}

	ct, _ := crypto.Encrypt(key, "secret")
	_, err := crypto.Decrypt(wrongKey, ct)
	if err == nil {
		t.Fatal("expected error decrypting with wrong key")
	}
}

func TestEncrypt_IsDeterministicallyDifferent(t *testing.T) {
	// Each call produces a different ciphertext (random nonce).
	key := make([]byte, 32)
	ct1, _ := crypto.Encrypt(key, "hello")
	ct2, _ := crypto.Encrypt(key, "hello")
	if ct1 == ct2 {
		t.Fatal("two encryptions of the same plaintext should differ (random nonce)")
	}
}
