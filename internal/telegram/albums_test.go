package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func TestSlugBase(t *testing.T) {
	cases := map[string]string{
		"Отпуск 2026":       "otpusk-2026",
		"Summer, Sea & Sun": "summer-sea-sun",
		"  Щука!  ":         "schuka",
		"🎉":                 "",
		"Жёлтый ЁЖ":         "zheltyy-ezh",
	}
	for in, want := range cases {
		if got := slugBase(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := slugBase(strings.Repeat("длинное название ", 10)); len(got) > 40 || strings.HasSuffix(got, "-") {
		t.Errorf("long name: %q", got)
	}
}

func TestNewSlug(t *testing.T) {
	s := newSlug("Отпуск 2026")
	if !strings.HasPrefix(s, "otpusk-2026-") || len(s) != len("otpusk-2026-")+4 || !slugRe.MatchString(s) {
		t.Errorf("slug = %q", s)
	}
	if s := newSlug("🎉"); !strings.HasPrefix(s, "album-") {
		t.Errorf("empty base = %q", s)
	}
}

// tg rejects a keyboard with callback data over 64 bytes
func TestAlbumCallbackDataFits(t *testing.T) {
	uuid := "0123abcd-0123-4567-89ab-0123456789ab"
	ref := idHead(uuid) + ":" + uuid
	data := []string{
		"am:urmy:" + ref, "am:urv:" + ref, "am:ure:" + ref, "am:ua:" + ref,
		"am:dely:" + uuid, "am:descclr:" + uuid, "am:links:" + uuid,
		"am:lf:m:" + uuid, "am:lx:never:" + uuid, "am:lpwclr:" + uuid, "am:ldely:" + uuid, "am:lsclr:" + uuid,
	}
	for _, d := range data {
		if len(d) > 64 {
			t.Errorf("%q is %d bytes", d, len(d))
		}
	}
}

func TestInviteKeyboard(t *testing.T) {
	l := i18n.Default()
	k := inviteKeyboard(l, "a1", "https://photos.example.com")
	row := k.InlineKeyboard[0]
	if len(row) != 2 || row[0].CallbackData != "am:n:a1" || row[1].URL != "https://photos.example.com/albums/a1" {
		t.Errorf("keyboard = %+v", row)
	}
	if k := inviteKeyboard(l, "a1", ""); len(k.InlineKeyboard[0]) != 1 {
		t.Error("no public url, no immich button")
	}
	if got := inviteText(l, "", "<x>"); !strings.Contains(got, "&lt;x&gt;") {
		t.Errorf("album name not escaped: %q", got)
	}
}

func TestLinkExpiryShort(t *testing.T) {
	l := i18n.Get("en")
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.Local)
	past, future := now.Add(-time.Hour), now.Add(48*time.Hour)
	cases := []struct {
		at   *time.Time
		want string
	}{
		{nil, "no expiry"},
		{&past, "expired"},
		{&future, "until 10.12.2026"},
	}
	for _, c := range cases {
		if got := linkExpiryShort(l, immich.SharedLink{ExpiresAt: c.at}, now); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
