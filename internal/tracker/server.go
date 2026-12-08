package tracker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
)

type Store interface {
	UserIDByTrackerToken(ctx context.Context, token string) (int64, bool, error)
	InsertLocation(ctx context.Context, loc db.Location) (bool, error)
}

type Server struct {
	store       Store
	resolver    *geo.Resolver
	maxAccuracy float64
	logger      *slog.Logger
	limiter     *rateLimiter
	httpSrv     *http.Server
}

func New(addr string, store Store, resolver *geo.Resolver, maxAccuracy float64, logger *slog.Logger) *Server {
	s := &Server{
		store:       store,
		resolver:    resolver,
		maxAccuracy: maxAccuracy,
		logger:      logger,
		limiter:     newRateLimiter(60, time.Minute),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)

	for _, path := range []string{"/{token}", "/traccar/{token}", "/owntracks/{token}"} {
		mux.HandleFunc("GET "+path, s.handleTracker)
		mux.HandleFunc("POST "+path, s.handleTracker)
	}

	s.httpSrv = &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s
}

func (s *Server) Run(ctx context.Context) error {
	s.logger.Info("tracker listening", "addr", s.httpSrv.Addr)

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.httpSrv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.httpSrv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("tracker: shutdown: %w", err)
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("tracker: listen: %w", err)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")
}

func (s *Server) handleTracker(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if token == "" {
		http.NotFound(w, r)
		return
	}

	if !s.limiter.allow(clientIP(r), time.Now()) {
		http.Error(w, http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests)
		return
	}

	ctx := r.Context()
	tgID, ok, err := s.store.UserIDByTrackerToken(ctx, token)
	if err != nil {
		s.logger.Error("tracker lookup failed", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}

	serverNow := time.Now()
	proto, points, err := detectAndParse(r, serverNow)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		s.logger.Warn("tracker bad payload", "proto", proto, "err", err)
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}

	for _, p := range points {
		s.storePoint(ctx, tgID, proto, p, serverNow)
	}

	if proto == protocolOwnTracks {
		writeOwnTracksOK(w)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "OK")
}

func (s *Server) storePoint(ctx context.Context, tgID int64, proto protocol, p point, serverNow time.Time) {
	if p.Timestamp > serverNow.Unix()+300 {
		s.logger.Warn("tracker point in future, dropped",
			"tg_id", tgID, "source", proto, "timestamp", p.Timestamp)
		return
	}
	if p.Accuracy != nil && *p.Accuracy > s.maxAccuracy {
		s.logger.Debug("tracker point too inaccurate, dropped",
			"tg_id", tgID, "source", proto, "accuracy", *p.Accuracy)
		return
	}

	at := time.Unix(p.Timestamp, 0).UTC()
	tzName, offset := s.resolver.Resolve(p.Lat, p.Lon, at)

	_, err := s.store.InsertLocation(ctx, db.Location{
		TgID:           tgID,
		Source:         string(proto),
		Timestamp:      p.Timestamp,
		LocalTimestamp: p.Timestamp + int64(offset),
		TzName:         tzName,
		Lat:            p.Lat,
		Lon:            p.Lon,
		Accuracy:       p.Accuracy,
		Altitude:       p.Altitude,
		Speed:          p.Speed,
		Attrs:          p.Attrs,
	})
	if err != nil {
		s.logger.Error("insert location failed", "tg_id", tgID, "source", proto, "err", err)
	}
}

func writeOwnTracksOK(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "[]")
}

// the proxy appends the real peer to the end of x-forwarded-for; anything before it is client-supplied
func clientIP(r *http.Request) string {
	if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
		parts := strings.Split(values[len(values)-1], ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
