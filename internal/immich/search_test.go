package immich

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSmartSearch(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		if r.Header.Get("x-api-key") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"assets":{
			"count":2,"total":42,
			"items":[
				{"id":"a1","type":"IMAGE","originalFileName":"IMG_1.jpg","localDateTime":"2023-11-14T22:13:20.000Z","isFavorite":true},
				{"id":"a2","type":"VIDEO","originalFileName":"MOV_1.mov","localDateTime":"2023-11-15T10:00:00.000Z"}
			]
		}}`))
	}))
	defer srv.Close()

	assets, total, err := New(srv.URL, testLogger()).WithKey("secret").
		SmartSearch(context.Background(), "море на закате", 10, 0)
	if err != nil {
		t.Fatalf("SmartSearch: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/search/smart" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["query"] != "море на закате" || gotBody["size"] != float64(10) {
		t.Errorf("body = %v", gotBody)
	}
	if total != 42 || len(assets) != 2 {
		t.Fatalf("total = %d, assets = %d", total, len(assets))
	}
	if assets[0].ID != "a1" || !assets[0].IsFavorite || assets[0].Type != "IMAGE" {
		t.Errorf("first asset = %+v", assets[0])
	}
	if assets[1].Type != "VIDEO" {
		t.Errorf("second asset = %+v", assets[1])
	}
}

func TestSmartSearchPage(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"assets":{"items":[],"total":0}}`))
	}))
	defer srv.Close()

	if _, _, err := New(srv.URL, testLogger()).WithKey("k").SmartSearch(context.Background(), "x", 20, 2); err != nil {
		t.Fatalf("SmartSearch: %v", err)
	}
	if gotBody["page"] != float64(2) || gotBody["size"] != float64(20) {
		t.Errorf("body = %v", gotBody)
	}
}

func TestSmartSearchUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Missing permission"}`))
	}))
	defer srv.Close()

	_, _, err := New(srv.URL, testLogger()).WithKey("bad").SmartSearch(context.Background(), "x", 10, 0)
	if err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("err = %v, want unauthorized", err)
	}
}

func TestDownloadThumbnail(t *testing.T) {
	var gotPath, gotQuery, gotKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("size")
		gotKey = r.Header.Get("x-api-key")
		_, _ = w.Write([]byte("jpeg-bytes"))
	}))
	defer srv.Close()

	var data strings.Builder
	err := New(srv.URL, testLogger()).WithKey("secret").DownloadThumbnail(context.Background(), "a1", &data)
	if err != nil {
		t.Fatalf("DownloadThumbnail: %v", err)
	}
	if gotPath != "/api/assets/a1/thumbnail" || gotQuery != "preview" {
		t.Errorf("request = %s?size=%s", gotPath, gotQuery)
	}
	if gotKey != "secret" {
		t.Errorf("key = %q", gotKey)
	}
	if data.String() != "jpeg-bytes" {
		t.Errorf("data = %q", data.String())
	}
}

func TestAssetLink(t *testing.T) {
	if got := AssetLink("https://immich.example.com", "abc"); got != "https://immich.example.com/photos/abc" {
		t.Errorf("link = %q", got)
	}
	if got := AssetLink("", "abc"); got != "" {
		t.Errorf("link without public url = %q", got)
	}
}

func TestSearchAssetCreatedAt(t *testing.T) {
	asset := SearchAsset{LocalDateTime: "2023-11-14T22:13:20.000Z"}
	at, ok := asset.CreatedAt()
	if !ok || !at.Equal(time.Date(2023, 11, 14, 22, 13, 20, 0, time.UTC)) {
		t.Errorf("created at = %v, ok = %v", at, ok)
	}

	if _, ok := (SearchAsset{}).CreatedAt(); ok {
		t.Error("empty asset must have no time")
	}
}

func TestSmartSearchPageExif(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"assets":{"nextPage":"2","items":[
			{"id":"v1","type":"VIDEO","originalMimeType":"video/mp4","width":1920,"height":1080,"duration":83000,
			 "exifInfo":{"fileSizeInByte":8123456}},
			{"id":"p1","type":"IMAGE","width":null,"exifInfo":null}
		]}}`))
	}))
	defer srv.Close()

	res, err := New(srv.URL, testLogger()).WithKey("k").
		SmartSearchPage(context.Background(), SmartSearchParams{Query: "x", Size: 2, Page: 1, WithExif: true})
	if err != nil {
		t.Fatalf("SmartSearchPage: %v", err)
	}
	if gotBody["withExif"] != true || gotBody["page"] != float64(1) {
		t.Errorf("body = %v", gotBody)
	}
	if !res.HasNext || len(res.Items) != 2 {
		t.Fatalf("res = %+v", res)
	}
	v := res.Items[0]
	if v.FileSize != 8123456 || v.DurationMs != 83000 || v.Width != 1920 || v.MimeType != "video/mp4" {
		t.Errorf("video = %+v", v)
	}
	if p := res.Items[1]; p.FileSize != 0 || p.Width != 0 {
		t.Errorf("photo = %+v", p)
	}
}
