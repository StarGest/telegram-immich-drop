package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

type Config struct {
	BotToken        string
	TelegramAPIID   int64
	TelegramAPIHash string
	TelegramAPIURL  string

	ImmichURL       string
	ImmichPublicURL string

	PublicURL  string
	ListenAddr string

	// public https bases for links that tg and browsers open
	MediaPublicURL    string
	OriginalPublicURL string

	// trust cf-connecting-ip for rate limits, only safe behind cloudflare
	TrustCFHeader bool

	MediaSigningSecret    []byte
	MediaSigningSecretOld []byte
	MediaLinkTTL          time.Duration
	// zero means the original link never expires
	OriginalLinkTTL time.Duration

	InlinePageSize     int
	InlineMaxResults   int
	InlineCacheTime    time.Duration
	InlineMinQueryLen  int
	InlineQueryTimeout time.Duration
	InlineVideoMaxMB   int

	AdminIDs map[int64]struct{}

	EncryptionKey []byte
	DBPath        string

	TrackerMatchWindow     time.Duration
	BatchGeoFallbackWindow time.Duration
	ImmichGeoWindow        time.Duration
	GeoClusterRadius       int
	BatchWindow            time.Duration
	LocationRetention      time.Duration
	LocationMaxAccuracy    float64
	TrackerMaxSpeed        float64
	DefaultTimezone        *time.Location

	MaxConcurrentUploads int
	AlbumPageSize        int

	Geocoder           string
	NominatimURL       string
	DefaultMap         string
	NominatimUserAgent string

	LocalesDir string
	Lang       string

	LogLevel slog.Level
	// enables /gpx, the tracker point export
	Debug bool
}

func Load() (*Config, error) {
	loadDotEnv(".env")

	cfg := &Config{
		BotToken:        env("BOT_TOKEN", ""),
		TelegramAPIHash: env("TELEGRAM_API_HASH", ""),
		TelegramAPIURL:  strings.TrimRight(env("TELEGRAM_API_URL", "http://telegram-bot-api:8081"), "/"),
		ImmichURL:       strings.TrimRight(env("IMMICH_URL", ""), "/"),
		ImmichPublicURL: strings.TrimRight(env("IMMICH_PUBLIC_URL", ""), "/"),
		PublicURL:       strings.TrimRight(envAny("", "PUBLIC_URL", "TRACKER_BASE_URL"), "/"),
		ListenAddr:      envAny(":8080", "LISTEN_ADDR", "TRACKER_LISTEN_ADDR"),
		DBPath:          env("DB_PATH", "/data/bot.db"),
		LocalesDir:      env("LOCALES_DIR", "./locales"),
		Lang:            strings.ToLower(env("BOT_LANG", "en")),
	}

	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	if cfg.BotToken == "" {
		add("BOT_TOKEN is required")
	}

	apiID, err := strconv.ParseInt(env("TELEGRAM_API_ID", ""), 10, 64)
	if err != nil || apiID <= 0 {
		add("TELEGRAM_API_ID must be a positive integer")
	}
	cfg.TelegramAPIID = apiID

	if cfg.TelegramAPIHash == "" {
		add("TELEGRAM_API_HASH is required")
	}
	if cfg.ImmichURL == "" {
		add("IMMICH_URL is required")
	}
	if cfg.PublicURL == "" {
		add("PUBLIC_URL is required (TRACKER_BASE_URL still works)")
	}

	cfg.AdminIDs = parseIDs(env("ADMIN_IDS", ""))
	if len(cfg.AdminIDs) == 0 {
		add("ADMIN_IDS must contain at least one Telegram ID")
	}

	key, err := decodeKey(env("ENCRYPTION_KEY", ""))
	if err != nil {
		add("ENCRYPTION_KEY: %v", err)
	}
	cfg.EncryptionKey = key

	cfg.TrackerMatchWindow, err = minutesEnv("TRACKER_MATCH_WINDOW_MINUTES", 120)
	if err != nil {
		add("TRACKER_MATCH_WINDOW_MINUTES: %v", err)
	}
	cfg.ImmichGeoWindow, err = minutesEnv("IMMICH_GEO_WINDOW_MINUTES", 120)
	if err != nil {
		add("IMMICH_GEO_WINDOW_MINUTES: %v", err)
	}
	cfg.GeoClusterRadius, err = intEnv("GEO_CLUSTER_RADIUS_METERS", 2000)
	if err != nil || cfg.GeoClusterRadius <= 0 {
		add("GEO_CLUSTER_RADIUS_METERS: must be a positive integer")
	}
	cfg.BatchGeoFallbackWindow, err = hoursEnv("BATCH_GEO_FALLBACK_WINDOW_HOURS", 12)
	if err != nil {
		add("BATCH_GEO_FALLBACK_WINDOW_HOURS: %v", err)
	}
	cfg.BatchWindow, err = secondsEnv("BATCH_WINDOW_SECONDS", 300)
	if err != nil {
		add("BATCH_WINDOW_SECONDS: %v", err)
	}
	cfg.LocationRetention, err = daysEnv("LOCATION_RETENTION_DAYS", 90)
	if err != nil {
		add("LOCATION_RETENTION_DAYS: %v", err)
	}
	cfg.LocationMaxAccuracy, err = floatEnv("LOCATION_MAX_ACCURACY_M", 100)
	if err != nil {
		add("LOCATION_MAX_ACCURACY_M: %v", err)
	}
	cfg.TrackerMaxSpeed, err = floatEnv("TRACKER_MAX_SPEED_KMH", 250)
	if err != nil || cfg.TrackerMaxSpeed < 0 {
		add("TRACKER_MAX_SPEED_KMH must be a number, 0 turns the check off")
	}

	cfg.MaxConcurrentUploads, err = intEnv("MAX_CONCURRENT_UPLOADS", 2)
	if err != nil || cfg.MaxConcurrentUploads < 1 {
		add("MAX_CONCURRENT_UPLOADS must be a positive integer")
	}

	cfg.AlbumPageSize, err = intEnv("ALBUM_PAGE_SIZE", 20)
	if err != nil || cfg.AlbumPageSize < 1 || cfg.AlbumPageSize > 50 {
		add("ALBUM_PAGE_SIZE must be an integer between 1 and 50")
	}

	cfg.Geocoder = strings.ToLower(env("GEOCODER", "immich"))
	switch cfg.Geocoder {
	case "immich", "nominatim":
	default:
		add("GEOCODER must be \"immich\" or \"nominatim\", got %q", cfg.Geocoder)
	}
	cfg.DefaultMap = strings.ToLower(env("DEFAULT_MAP", "osm"))
	switch cfg.DefaultMap {
	case "osm", "google", "yandex":
	default:
		add("DEFAULT_MAP must be osm, google or yandex, got %q", cfg.DefaultMap)
	}
	cfg.NominatimURL = strings.TrimRight(env("NOMINATIM_URL", "https://nominatim.openstreetmap.org"), "/")
	cfg.NominatimUserAgent = env("NOMINATIM_USER_AGENT", "")
	if cfg.Geocoder == "nominatim" && cfg.NominatimUserAgent == "" {
		add("NOMINATIM_USER_AGENT is required when GEOCODER=nominatim (owner contact, e.g. \"immich-bot/1.0 (admin@example.com)\")")
	}

	tzName := env("DEFAULT_TIMEZONE", "Europe/Moscow")
	cfg.DefaultTimezone, err = time.LoadLocation(tzName)
	if err != nil {
		add("DEFAULT_TIMEZONE %q: %v", tzName, err)
	}

	cfg.LogLevel, err = levelEnv("LOG_LEVEL", slog.LevelInfo)
	if err != nil {
		add("LOG_LEVEL: %v", err)
	}

	cfg.Debug, err = boolEnv("DEBUG", false)
	if err != nil {
		add("DEBUG: %v", err)
	}

	loadMedia(cfg, add)

	if len(problems) > 0 {
		return nil, fmt.Errorf("invalid config:\n  - %s", strings.Join(problems, "\n  - "))
	}

	return cfg, nil
}

func loadMedia(cfg *Config, add func(string, ...any)) {
	cfg.MediaPublicURL = strings.TrimRight(env("MEDIA_PUBLIC_URL", cfg.PublicURL), "/")
	cfg.OriginalPublicURL = strings.TrimRight(env("ORIGINAL_PUBLIC_URL", cfg.MediaPublicURL), "/")
	for name, v := range map[string]string{
		"MEDIA_PUBLIC_URL":    cfg.MediaPublicURL,
		"ORIGINAL_PUBLIC_URL": cfg.OriginalPublicURL,
	} {
		// tg does not fetch plain http
		if v != "" && !strings.HasPrefix(v, "https://") {
			add("%s must start with https://", name)
		}
	}

	switch {
	case env("MEDIA_SIGNING_SECRET", "") != "":
		secret, err := decodeSecret(env("MEDIA_SIGNING_SECRET", ""))
		if err != nil {
			add("MEDIA_SIGNING_SECRET: %v", err)
		}
		cfg.MediaSigningSecret = secret
	case cfg.EncryptionKey != nil:
		secret, err := medialink.DeriveSecret(cfg.EncryptionKey)
		if err != nil {
			add("%v", err)
		}
		cfg.MediaSigningSecret = secret
	}
	if raw := env("MEDIA_SIGNING_SECRET_OLD", ""); raw != "" {
		secret, err := decodeSecret(raw)
		if err != nil {
			add("MEDIA_SIGNING_SECRET_OLD: %v", err)
		}
		cfg.MediaSigningSecretOld = secret
	}

	var err error
	cfg.TrustCFHeader, err = boolEnv("TRUST_CF_HEADER", false)
	if err != nil {
		add("TRUST_CF_HEADER: %v", err)
	}
	cfg.MediaLinkTTL, err = secondsEnv("MEDIA_LINK_TTL", 600)
	if err != nil {
		add("MEDIA_LINK_TTL: %v", err)
	}
	cfg.OriginalLinkTTL, err = secondsOrZeroEnv("ORIGINAL_LINK_TTL", 30*24*3600)
	if err != nil {
		add("ORIGINAL_LINK_TTL: %v", err)
	}
	if cfg.OriginalLinkTTL != 0 && cfg.OriginalLinkTTL < cfg.MediaLinkTTL {
		add("ORIGINAL_LINK_TTL must be 0 or not less than MEDIA_LINK_TTL")
	}

	cfg.InlinePageSize, err = intEnv("INLINE_PAGE_SIZE", 20)
	if err != nil || cfg.InlinePageSize < 1 || cfg.InlinePageSize > 50 {
		add("INLINE_PAGE_SIZE must be an integer between 1 and 50")
	}
	cfg.InlineMaxResults, err = intEnv("INLINE_MAX_RESULTS", 100)
	if err != nil || cfg.InlineMaxResults < cfg.InlinePageSize {
		add("INLINE_MAX_RESULTS must be an integer not less than INLINE_PAGE_SIZE")
	}
	cfg.InlineCacheTime, err = secondsOrZeroEnv("INLINE_CACHE_TIME", 60)
	if err != nil {
		add("INLINE_CACHE_TIME: %v", err)
	}
	// tg may serve a cached answer for cache_time, its links must still be alive when a tile is picked
	if cfg.MediaLinkTTL < cfg.InlineCacheTime+120*time.Second {
		add("MEDIA_LINK_TTL must be at least INLINE_CACHE_TIME + 120")
	}
	cfg.InlineMinQueryLen, err = intEnv("INLINE_MIN_QUERY_LEN", 2)
	if err != nil || cfg.InlineMinQueryLen < 1 {
		add("INLINE_MIN_QUERY_LEN must be a positive integer")
	}
	cfg.InlineQueryTimeout, err = secondsEnv("INLINE_QUERY_TIMEOUT", 7)
	if err != nil {
		add("INLINE_QUERY_TIMEOUT: %v", err)
	}
	cfg.InlineVideoMaxMB, err = intEnv("INLINE_VIDEO_MAX_MB", 20)
	if err != nil || cfg.InlineVideoMaxMB < 1 {
		add("INLINE_VIDEO_MAX_MB must be a positive integer")
	}
}

func (c *Config) IsAdmin(tgID int64) bool {
	_, ok := c.AdminIDs[tgID]
	return ok
}

func decodeKey(raw string) ([]byte, error) {
	if raw == "" {
		return nil, errors.New("required, generate with: openssl rand -base64 32")
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("must be valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("must be 32 bytes after base64 decode, got %d", len(key))
	}
	return key, nil
}

func decodeSecret(raw string) ([]byte, error) {
	secret, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("must be valid base64: %w", err)
	}
	if len(secret) < 32 {
		return nil, fmt.Errorf("must be at least 32 bytes after base64 decode, got %d", len(secret))
	}
	return secret, nil
}

func parseIDs(raw string) map[int64]struct{} {
	ids := make(map[int64]struct{})
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id == 0 {
			continue
		}
		ids[id] = struct{}{}
	}
	return ids
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return def
}

// first set key wins, older names stay as fallback
func envAny(def string, keys ...string) string {
	for _, k := range keys {
		if v := env(k, ""); v != "" {
			return v
		}
	}
	return def
}

func boolEnv(key string, def bool) (bool, error) {
	switch raw := strings.ToLower(env(key, "")); raw {
	case "":
		return def, nil
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return def, fmt.Errorf("must be true or false, got %q", raw)
	}
}

func intEnv(key string, def int) (int, error) {
	raw := env(key, "")
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def, fmt.Errorf("must be an integer, got %q", raw)
	}
	return v, nil
}

func floatEnv(key string, def float64) (float64, error) {
	raw := env(key, "")
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return def, fmt.Errorf("must be a number, got %q", raw)
	}
	return v, nil
}

func minutesEnv(key string, def int) (time.Duration, error) {
	v, err := intEnv(key, def)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("must be a positive integer")
	}
	return time.Duration(v) * time.Minute, nil
}

func hoursEnv(key string, def int) (time.Duration, error) {
	v, err := intEnv(key, def)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("must be a positive integer")
	}
	return time.Duration(v) * time.Hour, nil
}

func daysEnv(key string, def int) (time.Duration, error) {
	v, err := intEnv(key, def)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("must be a positive integer")
	}
	return time.Duration(v) * 24 * time.Hour, nil
}

func secondsEnv(key string, def int) (time.Duration, error) {
	v, err := intEnv(key, def)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("must be a positive integer")
	}
	return time.Duration(v) * time.Second, nil
}

func secondsOrZeroEnv(key string, def int) (time.Duration, error) {
	v, err := intEnv(key, def)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("must be a non-negative integer")
	}
	return time.Duration(v) * time.Second, nil
}

func levelEnv(key string, def slog.Level) (slog.Level, error) {
	switch strings.ToLower(env(key, "")) {
	case "":
		return def, nil
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return def, fmt.Errorf("must be one of debug, info, warn, error")
	}
}
