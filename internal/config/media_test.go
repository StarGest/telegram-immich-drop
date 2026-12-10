package config

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func mediaProblems(t *testing.T, env map[string]string) ([]string, *Config) {
	t.Helper()
	for _, k := range []string{"MEDIA_PUBLIC_URL", "ORIGINAL_PUBLIC_URL", "MEDIA_SIGNING_SECRET", "MEDIA_SIGNING_SECRET_OLD",
		"MEDIA_LINK_TTL", "ORIGINAL_LINK_TTL", "INLINE_PAGE_SIZE", "INLINE_MAX_RESULTS", "INLINE_CACHE_TIME",
		"INLINE_MIN_QUERY_LEN", "INLINE_QUERY_TIMEOUT", "INLINE_VIDEO_MAX_MB"} {
		t.Setenv(k, "")
	}
	for k, v := range env {
		t.Setenv(k, v)
	}

	cfg := &Config{PublicURL: "https://t.example.com", EncryptionKey: bytes.Repeat([]byte{3}, 32)}
	var problems []string
	loadMedia(cfg, func(f string, a ...any) { problems = append(problems, fmt.Sprintf(f, a...)) })
	return problems, cfg
}

func TestMediaDefaults(t *testing.T) {
	problems, cfg := mediaProblems(t, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if cfg.MediaPublicURL != "https://t.example.com" || cfg.OriginalPublicURL != cfg.MediaPublicURL {
		t.Fatalf("urls: %q %q", cfg.MediaPublicURL, cfg.OriginalPublicURL)
	}
	if len(cfg.MediaSigningSecret) != 32 {
		t.Fatal("secret must come from the encryption key")
	}
}

func TestMediaInvariants(t *testing.T) {
	cases := map[string]map[string]string{
		"MEDIA_LINK_TTL must be at least":  {"INLINE_CACHE_TIME": "300", "MEDIA_LINK_TTL": "400"},
		"must start with https://":         {"MEDIA_PUBLIC_URL": "http://x.example.com"},
		"ORIGINAL_LINK_TTL must be 0":      {"ORIGINAL_LINK_TTL": "60"},
		"INLINE_PAGE_SIZE":                 {"INLINE_PAGE_SIZE": "51"},
		"INLINE_MAX_RESULTS":               {"INLINE_PAGE_SIZE": "30", "INLINE_MAX_RESULTS": "20"},
		"MEDIA_SIGNING_SECRET: must be at": {"MEDIA_SIGNING_SECRET": "c2hvcnQ="},
	}
	for want, env := range cases {
		problems, _ := mediaProblems(t, env)
		if !strings.Contains(strings.Join(problems, "|"), want) {
			t.Errorf("%v: want %q in %v", env, want, problems)
		}
	}
}
