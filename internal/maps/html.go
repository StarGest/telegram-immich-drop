package maps

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	tags  = regexp.MustCompile(`(?is)<meta\s+([^>]+)>|<script\b([^>]*)>(.*?)</script\s*>`)
	attrs = regexp.MustCompile(`(?i)\b(property|name|content|type|id)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	state = regexp.MustCompile(`(?:__INITIAL_STATE__|APP_INITIALIZATION_STATE|initialState|__NEXT_DATA__)\s*[=:]\s*`)
)

func attributes(s string) map[string]string {
	m := map[string]string{}
	for _, a := range attrs.FindAllStringSubmatch(s, -1) {
		m[strings.ToLower(a[1])] = html.UnescapeString(a[2] + a[3] + a[4])
	}
	return m
}
func htmlPoint(body, provider string) Point {
	meta := map[string]string{}
	var ld, scripts []string
	for _, tag := range tags.FindAllStringSubmatch(body, 2048) {
		if tag[1] != "" {
			a := attributes(tag[1])
			key := a["property"]
			if key == "" {
				key = a["name"]
			}
			meta[strings.ToLower(key)] = a["content"]
			continue
		}
		a := attributes(tag[2])
		text := strings.TrimSpace(tag[3])
		switch {
		case strings.EqualFold(a["type"], "application/ld+json"):
			ld = append(ld, text)
		case a["id"] == "__NEXT_DATA__" || a["id"] == "initialState":
			scripts = append(scripts, text)
		default:
			if m := state.FindStringIndex(text); m != nil {
				scripts = append(scripts, text[m[1]:])
			}
		}
	}
	for _, prefix := range []string{"place:location:", "og:", "og:place:location:", ""} {
		if p := parsePair(meta[prefix+"latitude"], meta[prefix+"longitude"], false); p.valid() {
			return p
		}
	}
	for _, key := range []string{"geo.position", "icbm"} {
		if p := matchPoint(coordinates, meta[key], false); p.valid() {
			return p
		}
	}
	if u, err := url.Parse(meta["og:image"]); err == nil {
		for _, key := range []string{"pt", "markers", "ll", "center"} {
			v := u.Query().Get(key)
			if i := strings.LastIndexByte(v, '|'); i >= 0 {
				v = v[i+1:]
			}
			if p := matchPoint(coordinates, v, provider == Yandex || provider == "2gis" || provider == "amap"); p.valid() {
				return p
			}
		}
	}
	for _, text := range append(ld, scripts...) {
		var data any
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		if dec.Decode(&data) != nil {
			continue
		}
		if p := jsonPoint(data, provider, 0); p.valid() {
			return p
		}
	}
	return Point{}
}
func scalar(v any) string {
	switch x := v.(type) {
	case json.Number:
		return x.String()
	case string:
		return x
	}
	return ""
}
func jsonPoint(data any, provider string, depth int) Point {
	if depth > 40 {
		return Point{}
	}
	switch x := data.(type) {
	case map[string]any:
		for _, keys := range [][2]string{{"latitude", "longitude"}, {"lat", "lon"}, {"lat", "lng"}, {"lat", "long"}, {"y", "x"}} {
			if p := parsePair(scalar(x[keys[0]]), scalar(x[keys[1]]), false); p.valid() {
				return p
			}
		}
		for _, key := range []string{"geo", "geometry", "coordinates", "point", "location", "center", "position"} {
			v, ok := x[key]
			if !ok {
				continue
			}
			if a, ok := v.([]any); ok && len(a) == 2 {
				if p := parsePair(scalar(a[0]), scalar(a[1]), key == "coordinates" || provider == Yandex || provider == "2gis" || provider == "amap"); p.valid() {
					return p
				}
			}
			if p := jsonPoint(v, provider, depth+1); p.valid() {
				return p
			}
			delete(x, key)
		}
		for _, v := range x {
			if p := jsonPoint(v, provider, depth+1); p.valid() {
				return p
			}
		}
	case []any:
		if depth == 0 && provider == Google && len(x) > 0 {
			if a, ok := x[0].([]any); ok && len(a) >= 3 {
				if p := parsePair(scalar(a[2]), scalar(a[1]), false); p.valid() {
					return p
				}
			}
		}
		for _, v := range x {
			if p := jsonPoint(v, provider, depth+1); p.valid() {
				return p
			}
		}
	}
	return Point{}
}
