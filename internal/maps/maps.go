package maps

import (
	"fmt"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

const (
	OSM    = "osm"
	Google = "google"
	Yandex = "yandex"

	Default = Yandex
)

type Provider struct {
	ID    string
	Label string
}

func All(l *i18n.Locale) []Provider {
	return []Provider{
		{ID: OSM, Label: "OpenStreetMap"},
		{ID: Google, Label: "Google Maps"},
		{ID: Yandex, Label: l.T("maps.yandex")},
	}
}

func Valid(id string) bool {
	for _, p := range All(nil) {
		if p.ID == id {
			return true
		}
	}
	return false
}

func Label(l *i18n.Locale, id string) string {
	for _, p := range All(l) {
		if p.ID == id {
			return p.Label
		}
	}
	return Label(l, Default)
}

func OpenLabel(l *i18n.Locale, id string) string {
	switch id {
	case Google:
		return l.T("maps.open_google")
	case Yandex:
		return l.T("maps.open_yandex")
	default:
		return l.T("maps.open_osm")
	}
}

func URL(id string, lat, lon float64) string {
	switch id {
	case Google:
		return fmt.Sprintf("https://www.google.com/maps/search/?api=1&query=%.5f,%.5f", lat, lon)
	case Yandex:
		return fmt.Sprintf("https://yandex.ru/maps/?pt=%.5f,%.5f&z=16&l=map", lon, lat)
	default:
		return fmt.Sprintf("https://www.openstreetmap.org/?mlat=%.5f&mlon=%.5f#map=16/%.5f/%.5f", lat, lon, lat, lon)
	}
}
