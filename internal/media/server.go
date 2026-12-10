package media

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
	"github.com/StarGest/telegram-immich-drop/internal/ratelimit"
)

var ErrNoKey = errors.New("media: no api key")

type Users interface {
	User(ctx context.Context, tgID int64) (db.User, bool, error)
}

type Handler struct {
	signer  *medialink.Signer
	users   Users
	apiKey  func(db.User) (string, error)
	immich  *immich.Client
	isAdmin func(int64) bool
	logger  *slog.Logger

	// counts only bad tokens, tg fetches tiles from a small pool of ips
	badIP  *ratelimit.Limiter
	perUID *ratelimit.Limiter
	convs  chan struct{}

	TrustCF bool
}

func New(signer *medialink.Signer, users Users, apiKey func(db.User) (string, error),
	im *immich.Client, isAdmin func(int64) bool, logger *slog.Logger) *Handler {
	return &Handler{
		signer:  signer,
		users:   users,
		apiKey:  apiKey,
		immich:  im,
		isAdmin: isAdmin,
		logger:  logger,
		badIP:   ratelimit.New(60, time.Minute),
		perUID:  ratelimit.New(600, time.Minute),
		convs:   make(chan struct{}, min(runtime.NumCPU(), 4)),
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /m/{token}", h.serve(false))
	mux.HandleFunc("GET /o/{token}", h.serve(true))
}

func (h *Handler) serve(original bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		hdr := w.Header()
		hdr.Set("Cache-Control", "private, no-store")
		hdr.Set("Referrer-Policy", "no-referrer")
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("X-Robots-Tag", "noindex")
		// an svg original would run scripts on the bot domain
		hdr.Set("Content-Security-Policy", "sandbox; default-src 'none'")

		tok := r.PathValue("token")
		status, c := h.handle(w, r, tok, original)
		h.logger.Info("media", "kind", c.Kind, "uid", c.UserID, "tok", mask(tok),
			"status", status, "dur", time.Since(start).Round(time.Millisecond))
	}
}

func (h *Handler) handle(w http.ResponseWriter, r *http.Request, tok string, original bool) (int, medialink.Claims) {
	c, v, ok := h.parse(tok, original)
	if !ok {
		if !h.badIP.Allow(ratelimit.ClientIP(r, h.TrustCF), time.Now()) {
			return fail(w, http.StatusTooManyRequests), c
		}
		return fail(w, http.StatusNotFound), c
	}

	user, found, err := h.users.User(r.Context(), c.UserID)
	if err != nil {
		h.logger.Error("media user lookup failed", "err", err)
		return fail(w, http.StatusInternalServerError), c
	}
	if !found || (!user.IsAllowed && !h.isAdmin(user.TgID)) {
		return fail(w, http.StatusNotFound), c
	}
	key, err := h.apiKey(user)
	if err != nil {
		if !errors.Is(err, ErrNoKey) {
			h.logger.Warn("media api key unreadable", "uid", c.UserID, "err", err)
		}
		return fail(w, http.StatusNotFound), c
	}

	if !h.perUID.Allow(strconv.FormatInt(user.TgID, 10), time.Now()) {
		return fail(w, http.StatusTooManyRequests), c
	}

	resp, err := h.immich.WithKey(key).OpenAsset(r.Context(), medialink.FormatUUID(c.AssetID), v, r.Header)
	if err != nil {
		if r.Context().Err() != nil {
			return 499, c
		}
		h.logger.Warn("media upstream failed", "uid", c.UserID, "err", err)
		return fail(w, http.StatusBadGateway), c
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	case http.StatusUnauthorized, http.StatusForbidden:
		h.logger.Warn("media upstream denied", "uid", c.UserID, "status", resp.StatusCode)
		return fail(w, http.StatusNotFound), c
	case http.StatusNotFound:
		return fail(w, http.StatusNotFound), c
	default:
		h.logger.Warn("media upstream status", "uid", c.UserID, "status", resp.StatusCode)
		return fail(w, http.StatusBadGateway), c
	}

	if v == immich.VariantThumb || v == immich.VariantPreview {
		return h.serveImage(w, r, resp, v), c
	}
	return h.stream(w, r, resp), c
}

func (h *Handler) parse(tok string, original bool) (medialink.Claims, immich.Variant, bool) {
	tok, ext, _ := strings.Cut(tok, ".")
	c, err := h.signer.Verify(tok, time.Now())
	if err != nil {
		return medialink.Claims{}, 0, false
	}

	var v immich.Variant
	var wantExt string
	switch c.Kind {
	case medialink.KindThumb:
		v, wantExt = immich.VariantThumb, "jpg"
	case medialink.KindPreview:
		v, wantExt = immich.VariantPreview, "jpg"
	case medialink.KindVideo:
		v, wantExt = immich.VariantVideo, "mp4"
	case medialink.KindOriginal:
		v = immich.VariantOriginal
	}
	if ext != wantExt || (c.Kind == medialink.KindOriginal) != original {
		return medialink.Claims{}, 0, false
	}
	return c, v, true
}

func (h *Handler) serveImage(w http.ResponseWriter, r *http.Request, resp *http.Response, v immich.Variant) int {
	if resp.StatusCode != http.StatusOK {
		return h.stream(w, r, resp)
	}

	select {
	case h.convs <- struct{}{}:
		defer func() { <-h.convs }()
	case <-r.Context().Done():
		return 499
	}

	spec := previewSpec
	if v == immich.VariantThumb {
		spec = thumbSpec
	}
	f, err := toJPEG(resp.Body, spec)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			h.logger.Warn("media convert failed", "err", err)
		}
		return fail(w, http.StatusBadGateway)
	}
	defer discard(f)

	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", time.Time{}, f)
	return http.StatusOK
}

var passHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Content-Disposition"}

func (h *Handler) stream(w http.ResponseWriter, r *http.Request, resp *http.Response) int {
	for _, k := range passHeaders {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	if w.Header().Get("Accept-Ranges") == "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}

	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return resp.StatusCode
	}
	// whole-response deadline would cut long videos, so push it forward on every write
	if _, err := io.Copy(&deadlineWriter{w: w, rc: http.NewResponseController(w)}, resp.Body); err != nil {
		h.logger.Debug("media stream aborted", "err", err)
	}
	return resp.StatusCode
}

type deadlineWriter struct {
	w  io.Writer
	rc *http.ResponseController
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	_ = d.rc.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return d.w.Write(p)
}

func fail(w http.ResponseWriter, code int) int {
	w.WriteHeader(code)
	return code
}

func mask(tok string) string {
	if len(tok) <= 6 {
		return "***"
	}
	return tok[:6] + "..."
}
