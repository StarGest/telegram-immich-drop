package immich

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSharedLinkURL(t *testing.T) {
	slug := "trip-k3f9"
	l := SharedLink{Key: "abc"}
	if got := l.URL("https://photos.example.com/"); got != "https://photos.example.com/share/abc" {
		t.Errorf("key url = %q", got)
	}
	l.Slug = &slug
	if got := l.URL("https://photos.example.com"); got != "https://photos.example.com/s/trip-k3f9" {
		t.Errorf("slug url = %q", got)
	}
	if got := l.URL(""); got != "" {
		t.Errorf("no base = %q", got)
	}
}

func TestCreateAlbumLinkPayload(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/shared-links" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"id":"l1","key":"k1","slug":"trip-k3f9","album":{"id":"a1"}}`))
	}))
	defer srv.Close()

	slug := "trip-k3f9"
	at := time.Date(2027, 1, 7, 10, 0, 0, 0, time.UTC)
	got, err := New(srv.URL, testLogger()).WithKey("k").CreateAlbumLink(context.Background(), "a1",
		SharedLink{Slug: &slug, ExpiresAt: &at, ShowMetadata: true, AllowDownload: true})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got.ID != "l1" || got.Album == nil || got.Album.ID != "a1" {
		t.Errorf("resp = %+v", got)
	}
	// immich turns upload on when the field is missing
	if v, ok := body["allowUpload"]; !ok || v != false {
		t.Errorf("allowUpload = %v %v", v, ok)
	}
	if body["type"] != "ALBUM" || body["albumId"] != "a1" || body["slug"] != slug {
		t.Errorf("body = %v", body)
	}
	if body["expiresAt"] != "2027-01-07T10:00:00Z" {
		t.Errorf("expiresAt = %v", body["expiresAt"])
	}
	if _, ok := body["password"]; ok {
		t.Error("create must not send a password field")
	}
}

func TestUpdateSharedLinkPassword(t *testing.T) {
	var bodies []map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		bodies = append(bodies, b)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"id":"l1"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, testLogger()).WithKey("k")
	ctx := context.Background()

	link := SharedLink{ID: "l1"}
	if _, err := c.UpdateSharedLink(ctx, link, nil); err != nil {
		t.Fatal(err)
	}
	empty, pw := "", "secret"
	if _, err := c.UpdateSharedLink(ctx, link, &empty); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateSharedLink(ctx, link, &pw); err != nil {
		t.Fatal(err)
	}
	if _, ok := bodies[0]["password"]; ok {
		t.Error("nil password must keep the current one")
	}
	if v, ok := bodies[1]["password"]; !ok || v != nil {
		t.Errorf("empty password must be null: %v %v", v, ok)
	}
	if bodies[2]["password"] != "secret" {
		t.Errorf("password = %v", bodies[2]["password"])
	}
	if v, ok := bodies[0]["slug"]; !ok || v != nil {
		t.Errorf("slug must always be sent: %v %v", v, ok)
	}

	status = http.StatusBadRequest
	slug := "taken"
	link.Slug = &slug
	if _, err := c.UpdateSharedLink(ctx, link, nil); !errors.Is(err, ErrSlugTaken) {
		t.Errorf("want ErrSlugTaken, got %v", err)
	}
	link.Slug = nil
	if _, err := c.UpdateSharedLink(ctx, link, nil); err == nil || errors.Is(err, ErrSlugTaken) {
		t.Errorf("no slug, no ErrSlugTaken: %v", err)
	}
}

func TestAlbumOwnerAndMembers(t *testing.T) {
	var a Album
	raw := `{"id":"a1","albumUsers":[{"role":"editor","user":{"id":"u2","name":"Bob"}},{"role":"owner","user":{"id":"u1","name":"Ann"}}]}`
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	if o, ok := a.Owner(); !ok || o.ID != "u1" {
		t.Errorf("owner = %+v %v", o, ok)
	}
	if m := a.Members(); len(m) != 1 || m[0].User.ID != "u2" {
		t.Errorf("members = %+v", m)
	}
}
