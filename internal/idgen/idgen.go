package idgen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

func UUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("idgen: uuid: %w", err)
	}

	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func Hex(n int) (string, error) {
	if n <= 0 {
		return "", fmt.Errorf("idgen: hex: n must be positive")
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("idgen: hex: %w", err)
	}
	return hex.EncodeToString(b), nil
}
