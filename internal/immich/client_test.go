package immich

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestReverseGeocode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/map/reverse-geocode" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("lat") != "55.750000" || r.URL.Query().Get("lon") != "37.620000" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"city":"Москва","state":"Москва","country":"Россия"}]`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())
	place, err := client.WithKey("secret").ReverseGeocode(context.Background(), 55.75, 37.62)
	if err != nil {
		t.Fatalf("ReverseGeocode: %v", err)
	}
	if place != "Москва, Россия" {
		t.Errorf("place = %q", place)
	}
}

func TestReverseGeocodeEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())
	place, err := client.WithKey("secret").ReverseGeocode(context.Background(), 0, 0)
	if err != nil || place != "" {
		t.Errorf("place = %q, err = %v", place, err)
	}
}

func TestValidateKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/users/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Invalid API key"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"u1","email":"a@b.c","name":"Alice"}`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())

	user, err := client.WithKey("secret").ValidateKey(context.Background())
	if err != nil {
		t.Fatalf("ValidateKey: %v", err)
	}
	if user.ID != "u1" || user.DisplayName() != "Alice" {
		t.Errorf("user = %+v", user)
	}

	_, err = client.WithKey("bad").ValidateKey(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestNoRetryOnUnauthorized(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Invalid API key"}`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())
	_, err := client.WithKey("bad").ValidateKey(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
	if calls != 1 {
		t.Errorf("requests = %d, want 1: 401 must not be retried", calls)
	}
}

func TestRemoveFromAlbum(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())
	if err := client.WithKey("k").RemoveFromAlbum(context.Background(), "alb1", []string{"a1", "a2"}); err != nil {
		t.Fatalf("RemoveFromAlbum: %v", err)
	}
	if method != http.MethodDelete || path != "/api/albums/alb1/assets" {
		t.Errorf("request = %s %s", method, path)
	}
	if !strings.Contains(body, `"a1"`) || !strings.Contains(body, `"a2"`) {
		t.Errorf("body = %s", body)
	}

	if err := client.WithKey("k").RemoveFromAlbum(context.Background(), "alb1", nil); err != nil {
		t.Errorf("empty ids: %v", err)
	}
}

func TestUploadAssetCreated(t *testing.T) {
	var gotFields map[string]string
	var gotContent []byte
	var gotFilename string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/assets" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		gotFields = map[string]string{}
		for _, key := range []string{"deviceAssetId", "filename", "fileCreatedAt", "fileModifiedAt"} {
			gotFields[key] = r.FormValue(key)
		}

		file, header, err := r.FormFile("assetData")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		gotFilename = header.Filename
		gotContent, _ = io.ReadAll(file)

		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"asset-1","status":"created"}`))
	}))
	defer srv.Close()

	created := time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)
	res, err := New(srv.URL, testLogger()).WithKey("k").UploadAsset(context.Background(), UploadRequest{
		Filename:   "IMG_0001.jpg",
		MIME:       "image/jpeg",
		CreatedAt:  created,
		ModifiedAt: created,
		File:       strings.NewReader("file-body"),
	})
	if err != nil {
		t.Fatalf("UploadAsset: %v", err)
	}
	if res.AssetID != "asset-1" || res.Duplicate {
		t.Errorf("result = %+v", res)
	}
	if string(gotContent) != "file-body" {
		t.Errorf("file content = %q", gotContent)
	}
	if gotFilename != "IMG_0001.jpg" {
		t.Errorf("filename = %q", gotFilename)
	}
	if gotFields["deviceAssetId"] != "" {
		t.Errorf("deviceAssetId = %q", gotFields["deviceAssetId"])
	}
	if gotFields["fileCreatedAt"] != created.Format(time.RFC3339) {
		t.Errorf("fileCreatedAt = %q", gotFields["fileCreatedAt"])
	}
}

func TestUploadAssetDuplicate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"asset-1","status":"duplicate"}`))
	}))
	defer srv.Close()

	res, err := New(srv.URL, testLogger()).WithKey("k").UploadAsset(context.Background(), UploadRequest{
		Filename:   "a.jpg",
		CreatedAt:  time.Now(),
		ModifiedAt: time.Now(),
		File:       strings.NewReader("x"),
	})
	if err != nil {
		t.Fatalf("UploadAsset: %v", err)
	}
	if !res.Duplicate {
		t.Error("duplicate must be true for 200 OK")
	}
}

func TestUploadAssetServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	}))
	defer srv.Close()

	_, err := New(srv.URL, testLogger()).WithKey("k").UploadAsset(context.Background(), UploadRequest{
		Filename:   "a.jpg",
		CreatedAt:  time.Now(),
		ModifiedAt: time.Now(),
		File:       strings.NewReader("x"),
	})
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateAssetsPayload(t *testing.T) {
	var payload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/assets" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	when := time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)
	lat, lon := 55.75, 37.61
	desc := "hello"

	err := New(srv.URL, testLogger()).WithKey("k").UpdateAssets(context.Background(), AssetPatch{
		IDs:              []string{"a", "b"},
		DateTimeOriginal: &when,
		Latitude:         &lat,
		Longitude:        &lon,
		Description:      &desc,
	})
	if err != nil {
		t.Fatalf("UpdateAssets: %v", err)
	}

	if ids, ok := payload["ids"].([]any); !ok || len(ids) != 2 {
		t.Errorf("ids = %v", payload["ids"])
	}
	if payload["dateTimeOriginal"] != when.Format(time.RFC3339) {
		t.Errorf("dateTimeOriginal = %v", payload["dateTimeOriginal"])
	}
	if payload["latitude"] != lat || payload["longitude"] != lon {
		t.Errorf("coords = %v/%v", payload["latitude"], payload["longitude"])
	}
	if payload["description"] != desc {
		t.Errorf("description = %v", payload["description"])
	}
}

func TestListAlbumsMergesWithoutDuplicates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RawQuery {
		case "":
			_, _ = w.Write([]byte(`[{"id":"1","albumName":"B","assetCount":2},{"id":"2","albumName":"A","assetCount":1}]`))
		case "isShared=true":
			_, _ = w.Write([]byte(`[{"id":"2","albumName":"A","assetCount":1,"shared":true},{"id":"3","albumName":"C"}]`))
		default:
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
	}))
	defer srv.Close()

	albums, err := New(srv.URL, testLogger()).WithKey("k").ListAlbums(context.Background())
	if err != nil {
		t.Fatalf("ListAlbums: %v", err)
	}
	if len(albums) != 3 {
		t.Fatalf("albums = %d, want 3", len(albums))
	}
	if albums[0].AlbumName != "A" || albums[1].AlbumName != "B" || albums[2].AlbumName != "C" {
		t.Errorf("order = %v", []string{albums[0].AlbumName, albums[1].AlbumName, albums[2].AlbumName})
	}
}

func TestAlbumLink(t *testing.T) {
	if got := AlbumLink("https://immich.example.com/", "abc"); got != "https://immich.example.com/albums/abc" {
		t.Errorf("link = %q", got)
	}
	if got := AlbumLink("", "abc"); got != "" {
		t.Errorf("link without public url = %q", got)
	}
}

func TestSearchPlaces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/search/places" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("name") != "Красная площадь" {
			t.Errorf("name = %q", r.URL.Query().Get("name"))
		}
		_, _ = w.Write([]byte(`[{"name":"Красная площадь","admin1name":"Москва","admin2name":"","latitude":55.7539,"longitude":37.6208}]`))
	}))
	defer srv.Close()

	client := New(srv.URL, testLogger())
	places, err := client.WithKey("secret").SearchPlaces(context.Background(), "Красная площадь")
	if err != nil || len(places) != 1 {
		t.Fatalf("places = %+v, err = %v", places, err)
	}
	if places[0].DisplayName() != "Красная площадь, Москва" {
		t.Errorf("display = %q", places[0].DisplayName())
	}
}
