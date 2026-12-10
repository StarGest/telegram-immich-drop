package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

const assetID = "0b6f3c5e-1a2d-4c8e-9f10-aabbccddeeff"

type fakeUsers map[int64]db.User

func (f fakeUsers) User(_ context.Context, id int64) (db.User, bool, error) {
	u, ok := f[id]
	return u, ok, nil
}

type env struct {
	srv      *httptest.Server
	signer   *medialink.Signer
	upstream *httptest.Server
	gotKey   string
	gotURI   string
	gotRange string
	body     func(w http.ResponseWriter, r *http.Request)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{signer: medialink.NewSigner(bytes.Repeat([]byte{5}, 32), nil, 0)}
	e.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.gotKey, e.gotURI, e.gotRange = r.Header.Get("x-api-key"), r.URL.RequestURI(), r.Header.Get("Range")
		e.body(w, r)
	}))
	t.Cleanup(e.upstream.Close)

	users := fakeUsers{
		1: {TgID: 1, IsAllowed: true},
		2: {TgID: 2, IsAllowed: false},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(e.signer, users,
		func(u db.User) (string, error) { return "key-" + strings.Repeat("x", int(u.TgID)), nil },
		immich.New(e.upstream.URL, logger), func(int64) bool { return false }, logger)
	mux := http.NewServeMux()
	h.Register(mux)
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) url(prefix string, kind medialink.Kind, uid int64, ttl time.Duration, ext string) string {
	id, _ := medialink.ParseUUID(assetID)
	return e.srv.URL + prefix + e.signer.Sign(kind, uid, id, ttl, time.Now()) + ext
}

func get(t *testing.T, url string, hdr map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestVideoRange(t *testing.T) {
	e := newEnv(t)
	e.body = func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "v.mp4", time.Time{}, bytes.NewReader(bytes.Repeat([]byte("0123456789"), 100)))
	}
	u := e.url("/m/", medialink.KindVideo, 1, time.Hour, ".mp4")

	resp := get(t, u, map[string]string{"Range": "bytes=10-19"})
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 206 || string(body) != "0123456789" {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
	if resp.Header.Get("Content-Range") != "bytes 10-19/1000" || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("headers %v", resp.Header)
	}
	if e.gotKey != "key-x" || e.gotURI != "/api/assets/"+assetID+"/video/playback" || e.gotRange != "bytes=10-19" {
		t.Errorf("upstream: key %q uri %q range %q", e.gotKey, e.gotURI, e.gotRange)
	}
	for k, v := range map[string]string{"Cache-Control": "private, no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": "sandbox; default-src 'none'"} {
		if resp.Header.Get(k) != v {
			t.Errorf("%s = %q", k, resp.Header.Get(k))
		}
	}

	if resp := get(t, u, map[string]string{"Range": "bytes=5000-"}); resp.StatusCode != 416 {
		t.Errorf("out of range: %d", resp.StatusCode)
	}
}

func TestRejects(t *testing.T) {
	e := newEnv(t)
	e.body = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }

	id, _ := medialink.ParseUUID(assetID)
	expired := e.srv.URL + "/m/" + medialink.NewSigner(bytes.Repeat([]byte{5}, 32), nil, 0).
		Sign(medialink.KindVideo, 1, id, time.Second, time.Now().Add(-time.Hour)) + ".mp4"

	cases := map[string]string{
		"expired":        expired,
		"foreign secret": e.srv.URL + "/m/" + medialink.NewSigner(bytes.Repeat([]byte{6}, 32), nil, 0).Sign(medialink.KindVideo, 1, id, time.Hour, time.Now()) + ".mp4",
		"wrong ext":      e.url("/m/", medialink.KindVideo, 1, time.Hour, ".jpg"),
		"no ext":         e.url("/m/", medialink.KindVideo, 1, time.Hour, ""),
		"original on /m": e.url("/m/", medialink.KindOriginal, 1, time.Hour, ""),
		"video on /o":    e.url("/o/", medialink.KindVideo, 1, time.Hour, ".mp4"),
		"not allowed":    e.url("/m/", medialink.KindVideo, 2, time.Hour, ".mp4"),
		"unknown user":   e.url("/m/", medialink.KindVideo, 99, time.Hour, ".mp4"),
		"garbage":        e.srv.URL + "/m/garbage",
	}
	for name, u := range cases {
		resp := get(t, u, nil)
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 404 || len(body) != 0 {
			t.Errorf("%s: status %d body %q", name, resp.StatusCode, body)
		}
	}
	if e.gotURI != "" {
		t.Errorf("upstream was called: %s", e.gotURI)
	}
}

func TestOriginalNoExpiry(t *testing.T) {
	e := newEnv(t)
	e.body = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="a.jpg"`)
		_, _ = w.Write([]byte("orig"))
	}
	resp := get(t, e.url("/o/", medialink.KindOriginal, 1, 0, ""), nil)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "orig" || resp.Header.Get("Content-Disposition") == "" {
		t.Fatalf("status %d body %q hdr %v", resp.StatusCode, body, resp.Header)
	}
}

func TestUpstreamDenied(t *testing.T) {
	e := newEnv(t)
	e.body = func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }
	if resp := get(t, e.url("/o/", medialink.KindOriginal, 1, 0, ""), nil); resp.StatusCode != 404 {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func noisy(w, h int) image.Image {
	rnd := rand.New(rand.NewSource(1))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(rnd.Intn(256)), byte(rnd.Intn(256)), byte(rnd.Intn(256)), 255
	}
	return img
}

func TestPreviewShrinksNoise(t *testing.T) {
	var src bytes.Buffer
	if err := jpeg.Encode(&src, noisy(4000, 3000), &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	if src.Len() < 5_000_000 {
		t.Fatalf("test image is only %d bytes", src.Len())
	}

	e := newEnv(t)
	e.body = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(src.Bytes())
	}
	resp := get(t, e.url("/m/", medialink.KindPreview, 1, time.Hour, ".jpg"), nil)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("status %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if len(body) > 5<<20 {
		t.Fatalf("preview is %d bytes", len(body))
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil || max(img.Bounds().Dx(), img.Bounds().Dy()) > 1440 {
		t.Fatalf("decode: %v, %v", err, img.Bounds())
	}
}

func TestSmallJpegPassthrough(t *testing.T) {
	var src bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for x := range 200 {
		img.Set(x, 5, color.RGBA{R: 255, A: 255})
	}
	_ = jpeg.Encode(&src, img, nil)

	f, err := toJPEG(bytes.NewReader(src.Bytes()), thumbSpec)
	if err != nil {
		t.Fatal(err)
	}
	defer discard(f)
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, src.Bytes()) {
		t.Error("small jpeg must pass as is")
	}
}

func TestNotAnImage(t *testing.T) {
	if _, err := toJPEG(strings.NewReader("<html>"), previewSpec); err == nil {
		t.Fatal("html must fail")
	}
}

func TestWebpToJpeg(t *testing.T) {
	// 1x1 lossless webp
	raw, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	f, err := toJPEG(bytes.NewReader(raw), thumbSpec)
	if err != nil {
		t.Fatalf("toJPEG: %v", err)
	}
	defer discard(f)
	if _, err := jpeg.Decode(f); err != nil {
		t.Fatalf("result is not a jpeg: %v", err)
	}
}
