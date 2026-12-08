package maps

import (
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestURL(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{OSM, "https://www.openstreetmap.org/?mlat=55.75000&mlon=37.62000#map=16/55.75000/37.62000"},
		{Google, "https://www.google.com/maps/search/?api=1&query=55.75000,37.62000"},
		{Yandex, "https://yandex.ru/maps/?pt=37.62000,55.75000&z=16&l=map"},
		{"unknown", "https://www.openstreetmap.org/?mlat=55.75000&mlon=37.62000#map=16/55.75000/37.62000"},
	}

	for _, c := range cases {
		if got := URL(c.provider, 55.75, 37.62); got != c.want {
			t.Errorf("URL(%q) = %q, want %q", c.provider, got, c.want)
		}
	}
}

func TestValidAndLabel(t *testing.T) {
	for _, p := range All(i18n.Default()) {
		if !Valid(p.ID) {
			t.Errorf("%q must be valid", p.ID)
		}
		if Label(i18n.Default(), p.ID) != p.Label {
			t.Errorf("Label(%q) = %q", p.ID, Label(i18n.Default(), p.ID))
		}
	}
	if Valid("bing") {
		t.Error("bing must not be valid")
	}
	if Label(i18n.Default(), "") != "Яндекс.Карты" {
		t.Errorf("empty provider label = %q, want default Yandex", Label(i18n.Default(), ""))
	}
}
