package maps

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Link struct {
	u        *url.URL
	provider string
}
type Point struct{ Lat, Lon float64 }

func (p Point) valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lon >= -180 && p.Lon <= 180 && (p.Lat != 0 || p.Lon != 0)
}

var linkPattern = regexp.MustCompile(`(?i)\b(?:(?:https?|ge0|om|mapsme|waze)://|geo:|(?:[a-z0-9-]+\.)+[a-z]{2,}/)[^\s<>"'«»]+`)

func FirstLink(text string) *Link {
	raw := strings.TrimRight(linkPattern.FindString(text), ".,;:!?)]}")
	if raw == "" {
		return nil
	}
	if !strings.Contains(raw, "://") && !strings.HasPrefix(strings.ToLower(raw), "geo:") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return classify(u)
}
func classify(u *url.URL) *Link {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	path := strings.ToLower(u.Path)
	mapsPath := path == "/maps" || strings.HasPrefix(path, "/maps/")
	provider := ""
	switch u.Scheme {
	case "ge0", "om", "mapsme":
		provider = "organic"
	case "geo":
		provider = OSM
	case "waze":
		provider = "waze"
	case "http", "https":
		switch host {
		case "yandex.ru", "yandex.com", "ya.ru", "yandex.kz", "yandex.by", "yandex.uz", "yandex.com.tr":
			if mapsPath || strings.HasPrefix(path, "/map-widget/") {
				provider = Yandex
			}
		case "maps.yandex.ru", "maps.yandex.com", "yandex.maps.yandex.ru":
			provider = Yandex
		case "2gis.ru", "2gis.com", "go.2gis.com", "2gis.kz", "2gis.kg", "2gis.uz", "2gis.ae", "2gis.by", "2gis.am", "2gis.az", "2gis.ge", "2gis.cl":
			provider = "2gis"
		case "google.com", "google.ru", "google.co.uk", "google.de", "google.fr", "google.co.jp", "google.ca", "google.com.au", "google.es", "google.it", "google.co.in", "goo.gl":
			if mapsPath {
				provider = Google
			}
		case "maps.google.com", "maps.google.ru", "maps.google.co.uk", "maps.app.goo.gl", "maps.google.de", "maps.google.co.jp":
			provider = Google
		case "maps.apple.com", "maps.apple":
			provider = "apple"
		case "waze.com", "ul.waze.com":
			provider = "waze"
		case "omaps.app", "maps.me", "ge0.me", "omaps.me":
			provider = "organic"
		case "osmand.net", "openstreetmap.org", "osm.org", "openstreetmap.ru":
			provider = OSM
		case "amap.com", "uri.amap.com", "surl.amap.com", "ditu.amap.com", "m.amap.com", "gaode.com":
			provider = "amap"
		}
	}
	if provider == "" {
		return nil
	}
	return &Link{u, provider}
}

const number = `([+-]?[0-9]+(?:\.[0-9]+)?)`
const pair = number + `\s*[,;]\s*` + number

var (
	coordinates   = regexp.MustCompile(`^\s*` + pair + `(?:$|[,/;~(\s])`)
	googlePin     = regexp.MustCompile(`!3d` + number + `!4d` + number + `(?:!|/|$|[?&#])`)
	pathPoint     = regexp.MustCompile(`(?:^|/|@)` + pair + `(?:$|[,/])`)
	fragmentPoint = regexp.MustCompile(`^(?:map=)?[0-9.]+/` + number + `/` + number + `(?:/|$|&)`)
)

func parsePair(a, b string, swap bool) Point {
	x, e := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, f := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if e != nil || f != nil {
		return Point{}
	}
	if swap {
		return Point{y, x}
	}
	return Point{x, y}
}
func matchPoint(re *regexp.Regexp, text string, swap bool) Point {
	if m := re.FindStringSubmatch(text); m != nil {
		return parsePair(m[1], m[2], swap)
	}
	return Point{}
}
func (l *Link) direct() Point {
	u := l.u
	q := u.Query()
	frag, _ := url.ParseQuery(u.Fragment)
	if l.provider == "organic" {
		code, _, _ := strings.Cut(strings.TrimLeft(u.Path, "/"), "/")
		if u.Scheme == "ge0" || u.Scheme == "om" || u.Scheme == "mapsme" {
			code = u.Host
		}
		if p := decodeGe0(code); p.valid() {
			return p
		}
		if p := matchPoint(coordinates, code, false); p.valid() {
			return p
		}
	}
	if l.provider == Google {
		if p := matchPoint(googlePin, u.Path+"!"+q.Get("data")+"!"+u.Fragment, false); p.valid() {
			return p
		}
	}
	if p := parsePair(q.Get("mlat"), q.Get("mlon"), false); p.valid() {
		return p
	}
	if p := parsePair(q.Get("lat"), q.Get("lon"), false); p.valid() {
		return p
	}
	swap := l.provider == Yandex || l.provider == "2gis" || l.provider == "amap"
	for _, k := range []string{"pt", "whatshere[point]", "position", "coordinate", "destination", "daddr", "query", "q", "point", "pin", "ll", "sll", "m", "center"} {
		for _, v := range []string{q.Get(k), frag.Get(k)} {
			if p := matchPoint(coordinates, strings.TrimPrefix(v, "loc:"), swap); p.valid() {
				return p
			}
		}
		if k == "pin" && l.provider == "2gis" {
			if p := matchPoint(pathPoint, u.Path, true); p.valid() {
				return p
			}
		}
	}
	if p := matchPoint(fragmentPoint, u.Fragment, false); p.valid() {
		return p
	}
	if p := matchPoint(coordinates, u.Fragment, swap); p.valid() {
		return p
	}
	if u.Scheme == "geo" {
		return matchPoint(coordinates, u.Opaque, false)
	}
	return matchPoint(pathPoint, u.Path, swap)
}
