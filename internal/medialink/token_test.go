package medialink

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

var testSecret = bytes.Repeat([]byte{7}, 32)

func testAsset() [16]byte {
	id, _ := ParseUUID("0b6f3c5e-1a2d-4c8e-9f10-aabbccddeeff")
	return id
}

func TestRoundTrip(t *testing.T) {
	s := NewSigner(testSecret, nil, 5*time.Minute)
	now := time.Unix(1_800_000_000, 0)
	tok := s.Sign(KindPreview, 42, testAsset(), 10*time.Minute, now)

	if len(tok) > 64 {
		t.Fatalf("token is %d bytes", len(tok))
	}
	c, err := s.Verify(tok, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if c.UserID != 42 || c.Kind != KindPreview || c.AssetID != testAsset() {
		t.Fatalf("claims: %+v", c)
	}
	if got := FormatUUID(c.AssetID); got != "0b6f3c5e-1a2d-4c8e-9f10-aabbccddeeff" {
		t.Fatalf("uuid: %s", got)
	}
}

func TestExpiry(t *testing.T) {
	s := NewSigner(testSecret, nil, 5*time.Minute)
	now := time.Unix(1_800_000_000, 0)
	tok := s.Sign(KindThumb, 1, testAsset(), 10*time.Minute, now)

	if _, err := s.Verify(tok, now.Add(10*time.Minute)); err != nil {
		t.Fatalf("must live at least the ttl: %v", err)
	}
	if _, err := s.Verify(tok, now.Add(16*time.Minute)); !errors.Is(err, ErrExpired) {
		t.Fatalf("want ErrExpired, got %v", err)
	}
}

func TestBucketGivesSameToken(t *testing.T) {
	s := NewSigner(testSecret, nil, 5*time.Minute)
	base := time.Unix(1_800_000_000, 0).Truncate(5 * time.Minute)
	a := s.Sign(KindThumb, 1, testAsset(), 10*time.Minute, base.Add(10*time.Second))
	b := s.Sign(KindThumb, 1, testAsset(), 10*time.Minute, base.Add(4*time.Minute))
	if a != b {
		t.Fatal("tokens in one bucket must match")
	}
}

func TestNoExpiry(t *testing.T) {
	s := NewSigner(testSecret, nil, 5*time.Minute)
	tok := s.Sign(KindOriginal, 1, testAsset(), 0, time.Unix(1_800_000_000, 0))
	c, err := s.Verify(tok, time.Unix(1_900_000_000, 0))
	if err != nil || !c.Exp.IsZero() {
		t.Fatalf("Verify: %v, exp %v", err, c.Exp)
	}
}

func TestTamper(t *testing.T) {
	s := NewSigner(testSecret, nil, 0)
	now := time.Unix(1_800_000_000, 0)
	tok := []byte(s.Sign(KindVideo, 1, testAsset(), time.Hour, now))

	for i := range tok {
		bad := bytes.Clone(tok)
		bad[i] ^= 1
		if _, err := s.Verify(string(bad), now); err == nil {
			t.Fatalf("byte %d: tampered token passed", i)
		}
	}
}

func TestSecrets(t *testing.T) {
	oldKey := bytes.Repeat([]byte{1}, 32)
	now := time.Unix(1_800_000_000, 0)
	tok := NewSigner(oldKey, nil, 0).Sign(KindThumb, 1, testAsset(), time.Hour, now)

	if _, err := NewSigner(testSecret, nil, 0).Verify(tok, now); !errors.Is(err, ErrBadMAC) {
		t.Fatalf("foreign secret: %v", err)
	}
	if _, err := NewSigner(testSecret, oldKey, 0).Verify(tok, now); err != nil {
		t.Fatalf("old secret must pass: %v", err)
	}
}

func TestFormat(t *testing.T) {
	s := NewSigner(testSecret, nil, 0)
	for _, tok := range []string{"", "x", "!!!!", "AAAA"} {
		if _, err := s.Verify(tok, time.Now()); !errors.Is(err, ErrFormat) {
			t.Fatalf("%q: %v", tok, err)
		}
	}
}

func TestParseUUID(t *testing.T) {
	for _, in := range []string{"", "../../etc/passwd", "0b6f3c5e-1a2d-4c8e-9f10-aabbccddeefg", "0b6f3c5e1a2d4c8e9f10aabbccddeeff"} {
		if _, err := ParseUUID(in); err == nil {
			t.Fatalf("%q must fail", in)
		}
	}
}

func TestDeriveSecret(t *testing.T) {
	a, err := DeriveSecret(testSecret)
	if err != nil || len(a) != 32 {
		t.Fatalf("DeriveSecret: %v, %d", err, len(a))
	}
	b, _ := DeriveSecret(bytes.Repeat([]byte{8}, 32))
	if bytes.Equal(a, b) {
		t.Fatal("different keys must give different secrets")
	}
}
