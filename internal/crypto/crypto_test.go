package crypto

import (
	"crypto/rand"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return key
}

func TestRoundTrip(t *testing.T) {
	c, err := New(testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	cases := []string{
		"",
		"short",
		"ключ с юникодом и пробелами",
		strings.Repeat("x", 4096),
	}

	for _, plain := range cases {
		enc, err := c.Encrypt(plain)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", plain, err)
		}
		if plain == "" && enc != "" {
			t.Errorf("empty plaintext must stay empty, got %q", enc)
		}

		dec, err := c.Decrypt(enc)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if dec != plain {
			t.Errorf("roundtrip mismatch: got %q, want %q", dec, plain)
		}
	}
}

func TestCiphertextIsRandomized(t *testing.T) {
	c, err := New(testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	first, err := c.Encrypt("same-plaintext")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	second, err := c.Encrypt("same-plaintext")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if first == second {
		t.Error("ciphertext must differ between calls (random nonce)")
	}
}

func TestDecryptRejectsForeignKey(t *testing.T) {
	first, err := New(testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	second, err := New(testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	enc, err := first.Encrypt("secret")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := second.Decrypt(enc); err == nil {
		t.Error("decrypt with another key must fail")
	}
}

func TestNewRejectsWrongKeySize(t *testing.T) {
	for _, size := range []int{0, 16, 31, 33} {
		if _, err := New(make([]byte, size)); err == nil {
			t.Errorf("key of %d bytes must be rejected", size)
		}
	}
}
