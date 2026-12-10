package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/config"
	"github.com/StarGest/telegram-immich-drop/internal/crypto"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/geocoder"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/media"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
	"github.com/StarGest/telegram-immich-drop/internal/telegram"
	"github.com/StarGest/telegram-immich-drop/internal/tracker"
)

// set at build time with -ldflags "-X main.version=..."
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	if err := i18n.Load(cfg.LocalesDir, cfg.Lang); err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:       cfg.LogLevel,
		ReplaceAttr: redactSecrets(cfg.BotToken, cfg.TelegramAPIHash),
	}))
	slog.SetDefault(logger)

	var langs []string
	for _, l := range i18n.Available() {
		langs = append(langs, l.Code)
	}
	logger.Info("locales loaded", "default", cfg.Lang, "available", langs)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	database.DefaultMap = cfg.DefaultMap
	defer database.Close()

	cipher, err := crypto.New(cfg.EncryptionKey)
	if err != nil {
		return err
	}

	resolver, err := geo.NewResolver(cfg.DefaultTimezone)
	if err != nil {
		return err
	}

	immichClient := immich.New(cfg.ImmichURL, logger)

	geocoderClient, err := geocoder.New(geocoder.Options{
		Provider:  cfg.Geocoder,
		BaseURL:   cfg.NominatimURL,
		UserAgent: cfg.NominatimUserAgent,
		Logger:    logger,
	}, immichClient)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	signer := medialink.NewSigner(cfg.MediaSigningSecret, cfg.MediaSigningSecretOld, medialink.DefaultBucket)
	mediaSrv := media.New(signer, database, func(u db.User) (string, error) {
		if u.ImmichAPIKeyEnc == "" {
			return "", media.ErrNoKey
		}
		key, err := cipher.Decrypt(u.ImmichAPIKeyEnc)
		if err == nil && key == "" {
			return "", media.ErrNoKey
		}
		return key, err
	}, immichClient, cfg.IsAdmin, logger)
	mediaSrv.TrustCF = cfg.TrustCFHeader
	mediaSrv.Register(mux)
	tracker.New(database, resolver, cfg.LocationMaxAccuracy, logger).Register(mux)

	// local bot api gets no updates until the token is detached from the cloud one
	if done, _, err := database.MetaGet(ctx, "cloud_logged_out"); err != nil {
		logger.Warn("read meta failed", "err", err)
	} else if done != "1" {
		if err := telegram.CloudLogout(ctx, cfg.BotToken); err != nil {
			logger.Warn("cloud logout failed", "err", err)
		} else {
			if err := database.MetaSet(ctx, "cloud_logged_out", "1"); err != nil {
				logger.Warn("save meta failed", "err", err)
			}
			logger.Info("token detached from cloud Bot API")
		}
	}

	tgBot, err := newTelegramBot(ctx, cfg, database, cipher, immichClient, geocoderClient, resolver, logger)
	if err != nil {
		return err
	}

	logger.Info("started",
		"version", version,
		"db", cfg.DBPath,
		"listen", cfg.ListenAddr,
		"admins", len(cfg.AdminIDs),
		"default_timezone", cfg.DefaultTimezone.String(),
	)

	errCh := make(chan error, 3)
	go func() {
		errCh <- serveHTTP(ctx, cfg.ListenAddr, mux, logger)
	}()
	go func() {
		errCh <- runLocationPurge(ctx, database, cfg.LocationRetention, logger)
	}()
	go func() {
		tgBot.Start(ctx)
		errCh <- nil
	}()

	// wait for all three: the db is closed on return and the bot may still be uploading
	var runErr error
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil && runErr == nil {
			runErr = err
		}
		stop()
	}

	logger.Info("shutdown")
	return runErr
}

func redactSecrets(secrets ...string) func([]string, slog.Attr) slog.Attr {
	mask := func(text string) string {
		for _, secret := range secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "***")
			}
		}
		return text
	}

	return func(_ []string, attr slog.Attr) slog.Attr {
		switch attr.Value.Kind() {
		case slog.KindString:
			attr.Value = slog.StringValue(mask(attr.Value.String()))
		case slog.KindAny:
			if err, ok := attr.Value.Any().(error); ok {
				attr.Value = slog.StringValue(mask(err.Error()))
			}
		}
		return attr
	}
}

func newTelegramBot(ctx context.Context, cfg *config.Config, database *db.DB, cipher *crypto.Cipher,
	immichClient *immich.Client, geocoderClient geocoder.Geocoder, resolver *geo.Resolver,
	logger *slog.Logger) (*telegram.Bot, error) {
	deadline := time.Now().Add(2 * time.Minute)
	delay := 2 * time.Second

	for {
		tgBot, err := telegram.New(ctx, cfg, database, cipher, immichClient, geocoderClient, resolver, logger)
		if err == nil {
			return tgBot, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("telegram: not reachable after retries: %w", err)
		}

		logger.Warn("telegram api not ready, retrying", "delay", delay.String(), "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}

		delay *= 2
		if delay > 15*time.Second {
			delay = 15 * time.Second
		}
	}
}

func runLocationPurge(ctx context.Context, database *db.DB, retention time.Duration, logger *slog.Logger) error {
	purge := func() {
		cutoff := time.Now().Add(-retention).Unix()
		deleted, err := database.PurgeLocations(ctx, cutoff)
		if err != nil {
			logger.Error("location purge failed", "err", err)
			return
		}
		if deleted > 0 {
			logger.Info("location purge done", "deleted", deleted)
		}
	}

	purge()

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			purge()
		}
	}
}

func serveHTTP(ctx context.Context, addr string, h http.Handler, logger *slog.Logger) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// media handlers lift this per response for streams
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	logger.Info("http listening", "addr", addr)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			// streams that outlive the grace period
			_ = srv.Close()
			return fmt.Errorf("http: shutdown: %w", err)
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("http: listen: %w", err)
	}
}
