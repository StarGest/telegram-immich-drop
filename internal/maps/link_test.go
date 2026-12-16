package maps

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestMapLinks(t *testing.T) {
	for _, raw := range []string{
		"Москва\nhttps://yandex.ru/maps/?ll=44,60&pt=37.6%2C55.7,pm2rdm", "ya.ru/maps/?ll=37.6,55.7", "https://2gis.ru/geo/37.6,55.7?m=11,22", "https://2gis.com/?m=37.6,55.7/16", "https://www.google.com/maps/place/name/@40,20,16z/data=!3d55.7!4d37.6!5m1", "https://maps.google.com/?q=55.7,37.6", "https://maps.apple.com/?sll=55.7,37.6", "https://ul.waze.com/ul?ll=55.7%2C37.6", "https://osmand.net/map#15/55.7/37.6", "https://www.openstreetmap.org/#map=16/55.7/37.6", "geo:55.7,37.6", "https://omaps.app/55.7,37.6/place", "https://google.com/maps/search/?api=1&query=55.7,37.6 https://ya.ru/maps/?ll=1,2",
	} {
		l := FirstLink(raw)
		if l == nil {
			t.Fatal(raw)
		}
		p, ok := l.resolve(context.Background(), fakeTransport(func(r *http.Request) (*http.Response, error) { t.Fatalf("unexpected HTTP %s", raw); return nil, nil }))
		if !ok || p != (Point{55.7, 37.6}) {
			t.Errorf("%s: %v", raw, p)
		}
	}
	for _, v := range []string{"ge0://B4srhdHVVt/Name", "https://omaps.app/B4srhdHVVt", "https://maps.me/4srhdHVVt"} {
		p := FirstLink(v).direct()
		if math.Abs(p.Lat-64.5234) > .00001 || math.Abs(p.Lon-12.1234) > .00001 {
			t.Fatal(v, p)
		}
	}
	p, ok := FirstLink("https://uri.amap.com/marker?position=116.397,39.908").Resolve(context.Background())
	if !ok || math.Abs(p.Lat-39.9066) > .0001 || math.Abs(p.Lon-116.39076) > .0001 {
		t.Fatal(p)
	}
	for _, raw := range []string{"cat", "https://yandex.ru/news", "https://maps.google.com.evil.example/", "https://example.org/test https://maps.apple.com/?ll=1,2"} {
		if FirstLink(raw) != nil {
			t.Error(raw)
		}
	}
}
func TestMapRedirect(t *testing.T) {
	for _, target := range []string{"/maps/?pt=37,55", "https://maps.google.com/?ll=55,37", "https://127.0.0.1/", "https://not.example/", "/maps/loop"} {
		calls := 0
		_, ok := FirstLink("https://ya.ru/maps/-/short").resolve(context.Background(), fakeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {target}}, Body: http.NoBody}, nil
		}))
		if target == "/maps/loop" {
			if calls != 11 || ok {
				t.Fatal(calls, ok)
			}
			continue
		}
		if calls != 1 || ok != strings.Contains(target, "?") {
			t.Fatal(target, calls, ok)
		}
	}
	for _, address := range []string{"127.0.0.1", "::1", "::ffff:192.168.1.1", "169.254.169.254", "10.0.0.1", "fd00::1", "100.64.0.1"} {
		if publicIP(netip.MustParseAddr(address)) {
			t.Fatal(address)
		}
	}
}
func TestMapHTML(t *testing.T) {
	for _, s := range []string{`<meta property="place:location:latitude" content="55"><meta content='37' property='place:location:longitude'>`, `<meta name="geo.position" content="55;37">`, `<meta property="og:image" content="https://example.com/?x=1&amp;center=55%2C37">`, `<script type="application/ld+json">{"geo":{"latitude":"55","longitude":37}}</script>`, `<script id="__NEXT_DATA__">{"point":{"lat":55,"lon":37}}</script>`, `<script>window.__INITIAL_STATE__ = {"coordinates":[37,55]};</script>`, `<script>window.APP_INITIALIZATION_STATE=[[1000,37,55]];</script>`} {
		p, ok := FirstLink("https://maps.app.goo.gl/short").resolve(context.Background(), fakeTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(s))}, nil
		}))
		if !ok || p != (Point{55, 37}) {
			t.Error(s, p)
		}
	}
	for _, v := range []string{"0,0", "91,40", "0,181", "NaN,1"} {
		if FirstLink("https://maps.apple.com/?ll=" + v).direct().valid() {
			t.Fatal(v)
		}
	}
}
