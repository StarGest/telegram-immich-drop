package medialink

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Kind uint8

const (
	KindThumb Kind = iota + 1
	KindPreview
	KindVideo
	KindOriginal
)

// links built in one bucket are identical, tg reuses what it already fetched
const DefaultBucket = 5 * time.Minute

const (
	version = 1
	macLen  = 16
	bodyLen = 1 + 1 + 8 + 16 + 4
	rawLen  = bodyLen + macLen
)

var (
	ErrFormat  = errors.New("medialink: bad token")
	ErrBadMAC  = errors.New("medialink: bad signature")
	ErrExpired = errors.New("medialink: expired")
)

type Claims struct {
	UserID  int64
	AssetID [16]byte
	Kind    Kind
	// zero means no expiry
	Exp time.Time
}

type Signer struct {
	cur    []byte
	old    []byte
	bucket time.Duration
}

// bucket rounds exp up, so the same query gives the same urls and tg reuses its cache
func NewSigner(cur, old []byte, bucket time.Duration) *Signer {
	return &Signer{cur: cur, old: old, bucket: bucket}
}

func DeriveSecret(key []byte) ([]byte, error) {
	secret, err := hkdf.Key(sha256.New, key, nil, "media-link-v1", 32)
	if err != nil {
		return nil, fmt.Errorf("medialink: derive secret: %w", err)
	}
	return secret, nil
}

// ttl 0 gives a link without expiry
func (s *Signer) Sign(kind Kind, uid int64, asset [16]byte, ttl time.Duration, now time.Time) string {
	var exp uint32
	if ttl > 0 {
		exp = uint32(s.roundUp(now.Add(ttl)).Unix())
	}

	raw := make([]byte, rawLen)
	raw[0] = version
	raw[1] = byte(kind)
	binary.BigEndian.PutUint64(raw[2:10], uint64(uid))
	copy(raw[10:26], asset[:])
	binary.BigEndian.PutUint32(raw[26:30], exp)
	copy(raw[bodyLen:], mac(s.cur, raw[:bodyLen]))
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (s *Signer) Verify(tok string, now time.Time) (Claims, error) {
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil || len(raw) != rawLen || raw[0] != version {
		return Claims{}, ErrFormat
	}
	kind := Kind(raw[1])
	if kind < KindThumb || kind > KindOriginal {
		return Claims{}, ErrFormat
	}

	body, got := raw[:bodyLen], raw[bodyLen:]
	ok := hmac.Equal(got, mac(s.cur, body))
	if !ok && len(s.old) > 0 {
		ok = hmac.Equal(got, mac(s.old, body))
	}
	if !ok {
		return Claims{}, ErrBadMAC
	}

	c := Claims{
		UserID: int64(binary.BigEndian.Uint64(raw[2:10])),
		Kind:   kind,
	}
	copy(c.AssetID[:], raw[10:26])
	if exp := binary.BigEndian.Uint32(raw[26:30]); exp != 0 {
		c.Exp = time.Unix(int64(exp), 0)
		if !now.Before(c.Exp) {
			return Claims{}, ErrExpired
		}
	}
	return c, nil
}

func (s *Signer) roundUp(t time.Time) time.Time {
	if s.bucket <= 0 {
		return t
	}
	return t.Truncate(s.bucket).Add(s.bucket)
}

func mac(secret, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write(body)
	return h.Sum(nil)[:macLen]
}

func ParseUUID(s string) ([16]byte, error) {
	var id [16]byte
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return id, ErrFormat
	}
	if _, err := hex.Decode(id[:], []byte(strings.ReplaceAll(s, "-", ""))); err != nil {
		return id, ErrFormat
	}
	return id, nil
}

func FormatUUID(id [16]byte) string {
	h := hex.EncodeToString(id[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
