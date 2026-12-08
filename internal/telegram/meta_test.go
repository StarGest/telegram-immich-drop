package telegram

import (
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestParseFilenameDate(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"IMG_20240102_153000.jpg", "2024:01:02 15:30:00"},
		{"PXL_20231231_235959123.mp4", "2023:12:31 23:59:59"},
		{"VID_20200101_000000.mov", "2020:01:01 00:00:00"},
		{"photo.jpg", ""},
		{"IMG_20241345_000000.jpg", ""},
		{"", ""},
	}

	for _, c := range cases {
		if got := parseFilenameDate(c.name); got != c.want {
			t.Errorf("parseFilenameDate(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseDateInput(t *testing.T) {
	moscow, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}

	withTime, ok := parseDateInput("02.01.2026 15:04", moscow)
	if !ok {
		t.Fatal("expected valid date")
	}
	want := time.Date(2026, 1, 2, 15, 4, 0, 0, moscow)
	if !withTime.Equal(want) {
		t.Errorf("date = %v, want %v", withTime, want)
	}

	dateOnly, ok := parseDateInput("2026-01-02", moscow)
	if !ok || dateOnly.Hour() != 0 || dateOnly.Minute() != 0 {
		t.Errorf("date only parsed as %v", dateOnly)
	}

	if _, ok := parseDateInput("не дата", moscow); ok {
		t.Error("garbage must not parse")
	}
}

func TestParseNaiveIn(t *testing.T) {
	utc := time.UTC
	parsed, ok := parseNaiveIn("2024:01:02 15:30:00", utc)
	if !ok {
		t.Fatal("expected parse")
	}
	if parsed.Unix() != time.Date(2024, 1, 2, 15, 30, 0, 0, utc).Unix() {
		t.Errorf("parsed = %v", parsed)
	}

	if _, ok := parseNaiveIn("2024-01-02T15:30:00Z", utc); ok {
		t.Error("ISO format must not parse as naive")
	}
}

func TestHumanDiff(t *testing.T) {
	cases := []struct {
		a, b int64
		want string
	}{
		{1000, 970, "30 сек"},
		{1000, 880, "2 мин"},
		{10000, 2800, "2 ч"},
		{400000, 140800, "3 дн"},
		{1000, 1030, "30 сек"},
	}

	for _, c := range cases {
		if got := humanDiff(i18n.Default(), c.a, c.b); got != c.want {
			t.Errorf("humanDiff(%d,%d) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

func TestForwardInfo(t *testing.T) {
	origin := &models.MessageOrigin{
		Type: models.MessageOriginTypeUser,
		MessageOriginUser: &models.MessageOriginUser{
			Date: 1700000000,
			SenderUser: models.User{
				ID:        42,
				FirstName: "Ivan",
				LastName:  "Petrov",
			},
		},
	}

	senderID, name, date := forwardInfo(origin)
	if senderID == nil || *senderID != 42 {
		t.Errorf("sender id = %v", senderID)
	}
	if name != "Ivan Petrov" {
		t.Errorf("name = %q", name)
	}
	if date != 1700000000 {
		t.Errorf("date = %d", date)
	}

	hidden := &models.MessageOrigin{
		Type: models.MessageOriginTypeHiddenUser,
		MessageOriginHiddenUser: &models.MessageOriginHiddenUser{
			Date:           1700000100,
			SenderUserName: "Hidden",
		},
	}
	senderID, name, date = forwardInfo(hidden)
	if senderID != nil {
		t.Errorf("hidden user must not expose id, got %v", senderID)
	}
	if name != "Hidden" || date != 1700000100 {
		t.Errorf("name=%q date=%d", name, date)
	}

	if _, _, date := forwardInfo(nil); date != 0 {
		t.Errorf("nil origin date = %d", date)
	}
}

func TestLoadZoneOffsets(t *testing.T) {
	cases := []struct {
		name   string
		offset int
		ok     bool
	}{
		{"+09:00", 9 * 3600, true},
		{"-03:30", -(3*3600 + 30*60), true},
		{"UTC+05:00", 5 * 3600, true},
		{"Europe/Moscow", 3 * 3600, true},
		{"+0900", 0, false},
		{"", 0, false},
	}
	at := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range cases {
		loc := loadZone(c.name)
		if (loc != nil) != c.ok {
			t.Errorf("loadZone(%q) ok = %v, want %v", c.name, loc != nil, c.ok)
			continue
		}
		if loc == nil {
			continue
		}
		if _, off := at.In(loc).Zone(); off != c.offset {
			t.Errorf("loadZone(%q) offset = %d, want %d", c.name, off, c.offset)
		}
	}
}
