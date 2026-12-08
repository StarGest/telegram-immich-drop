package geocoder

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestNewUnknownProvider(t *testing.T) {
	if _, err := New(Options{Provider: "yandex"}, nil); err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestNewNominatimRequiresUserAgent(t *testing.T) {
	if _, err := New(Options{Provider: ProviderNominatim}, nil); err == nil {
		t.Fatal("expected error without user agent")
	}
}

func TestNewDefaultsToImmich(t *testing.T) {
	g, err := New(Options{}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, ok := g.(*immichGeocoder); !ok {
		t.Fatalf("provider = %T, want *immichGeocoder", g)
	}
}

func TestNominatimSearch(t *testing.T) {
	var gotPath, gotQuery, gotUA, gotLang string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("q")
		gotUA = r.Header.Get("User-Agent")
		gotLang = r.URL.Query().Get("accept-language")
		_, _ = w.Write([]byte(`[
			{"name":"Красная площадь","display_name":"Красная площадь, Москва, Россия",
			 "lat":"55.7539","lon":"37.6208",
			 "address":{"road":"Красная площадь","city":"Москва","state":"Москва","country":"Россия"}},
			{"name":"","display_name":"ул. Тверская, 1, Москва, Россия",
			 "lat":"55.7650","lon":"37.6050",
			 "address":{"house_number":"1","road":"Тверская улица","city":"Москва","state":"Москва"}}
		]`))
	}))
	defer srv.Close()

	g := newNominatim(srv.URL, "immich-bot/1.0 (admin@example.com)", testLogger())

	places, err := g.Search(context.Background(), "ignored-key", "ru", "Красная площадь")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotPath != "/search" || gotQuery != "Красная площадь" {
		t.Errorf("path = %q, q = %q", gotPath, gotQuery)
	}
	if gotUA != "immich-bot/1.0 (admin@example.com)" {
		t.Errorf("user-agent = %q", gotUA)
	}
	if gotLang != "ru" {
		t.Errorf("accept-language = %q", gotLang)
	}
	if len(places) != 2 {
		t.Fatalf("places = %d", len(places))
	}
	if places[0].DisplayName() != "Красная площадь, Москва" {
		t.Errorf("display = %q", places[0].DisplayName())
	}
	if places[0].Latitude != 55.7539 || places[0].Longitude != 37.6208 {
		t.Errorf("coords = %v/%v", places[0].Latitude, places[0].Longitude)
	}
	if places[1].DisplayName() != "1 Тверская улица, Москва" {
		t.Errorf("display = %q", places[1].DisplayName())
	}
}

func TestNominatimReverse(t *testing.T) {
	var gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.URL.Query().Get("lat") == "" || r.URL.Query().Get("lon") == "" {
			t.Errorf("coords missing: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"display_name":"Москва, Россия",
			"address":{"city":"Москва","state":"Москва","country":"Россия"}}`))
	}))
	defer srv.Close()

	g := newNominatim(srv.URL, "immich-bot/1.0 (admin@example.com)", testLogger())
	name, err := g.Reverse(context.Background(), "", "ru", 55.75, 37.62)
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if gotPath != "/reverse" {
		t.Errorf("path = %q", gotPath)
	}
	if name != "Москва, Россия" {
		t.Errorf("name = %q", name)
	}
}

func TestNominatimServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	}))
	defer srv.Close()

	g := newNominatim(srv.URL, "bot/1.0 (a@b.c)", testLogger())
	_, err := g.Search(context.Background(), "", "ru", "x")
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want status 429", err)
	}
}

func TestPlaceDisplayNameDeduplicates(t *testing.T) {
	p := Place{Name: "Москва", Admin1: "Москва", Admin2: "Москва"}
	if got := p.DisplayName(); got != "Москва" {
		t.Errorf("display = %q", got)
	}
}

func TestUniqueByDisplayName(t *testing.T) {
	places := []Place{
		{Name: "Дубнинская улица", Admin1: "Москва", Latitude: 55.88, Longitude: 37.53},
		{Name: "Дубнинская улица", Admin1: "Москва", Latitude: 55.89, Longitude: 37.54},
		{Name: "Дубнинская улица", Admin1: "Москва", Latitude: 55.90, Longitude: 37.55},
		{Name: "Дубнинская улица", Admin1: "Москва", Latitude: 55.91, Longitude: 37.56},
		{Name: "Красная площадь", Admin1: "Москва", Latitude: 55.75, Longitude: 37.62},
	}
	got := Unique(places)
	if len(got) != 2 {
		t.Fatalf("places = %d, want 2", len(got))
	}
	if got[0].Latitude != 55.88 {
		t.Errorf("first kept = %v, want first occurrence", got[0].Latitude)
	}
	if got[1].Name != "Красная площадь" {
		t.Errorf("second = %q", got[1].Name)
	}
}

func TestNominatimSearchDeduplicates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"name":"Дубнинская улица","display_name":"Дубнинская улица, Москва","lat":"55.88","lon":"37.53","address":{"road":"Дубнинская улица","city":"Москва","state":"Москва"}},
			{"name":"Дубнинская улица","display_name":"Дубнинская улица, Москва","lat":"55.89","lon":"37.54","address":{"road":"Дубнинская улица","city":"Москва","state":"Москва"}},
			{"name":"Дубнинская улица","display_name":"Дубнинская улица, Москва","lat":"55.90","lon":"37.55","address":{"road":"Дубнинская улица","city":"Москва","state":"Москва"}},
			{"name":"Дубнинская улица","display_name":"Дубнинская улица, Москва","lat":"55.91","lon":"37.56","address":{"road":"Дубнинская улица","city":"Москва","state":"Москва"}}
		]`))
	}))
	defer srv.Close()

	g := newNominatim(srv.URL, "bot/1.0 (a@b.c)", testLogger())
	places, err := g.Search(context.Background(), "", "ru", "Дубнинская улица")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(places) != 1 {
		t.Fatalf("places = %d, want 1", len(places))
	}
	if places[0].DisplayName() != "Дубнинская улица, Москва" {
		t.Errorf("display = %q", places[0].DisplayName())
	}
}

func TestNominatimRateLimitSharedByAllCallers(t *testing.T) {
	var mu sync.Mutex
	var arrivals []time.Time

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrivals = append(arrivals, time.Now())
		mu.Unlock()
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	g := newNominatim(srv.URL, "bot/1.0 (a@b.c)", testLogger())

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = g.Search(context.Background(), "", "ru", "Москва")
		}()
	}
	wg.Wait()

	if len(arrivals) != 2 {
		t.Fatalf("requests = %d, want 2", len(arrivals))
	}
	if gap := arrivals[1].Sub(arrivals[0]); gap < time.Second {
		t.Errorf("gap = %v, want >= 1s: rate limit must be shared", gap)
	}
}
