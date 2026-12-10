package telegram

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/config"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

func TestInlinePageSize(t *testing.T) {
	cases := []struct{ size, max, page, want int }{
		{20, 100, 1, 20}, {20, 100, 5, 20}, {20, 100, 6, 0}, {20, 50, 3, 10}, {50, 50, 1, 50},
	}
	for _, c := range cases {
		if got := inlinePageSize(c.size, c.max, c.page); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}

func TestParseInlineOffset(t *testing.T) {
	for in, want := range map[string]int{"": 1, "1": 1, "7": 7} {
		if got, ok := parseInlineOffset(in); !ok || got != want {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"0", "-1", "x", "99999"} {
		if _, ok := parseInlineOffset(in); ok {
			t.Errorf("%q must fail", in)
		}
	}
}

func TestSlotSetCancelsPrevious(t *testing.T) {
	s := newSlotSet()
	first, doneFirst := s.begin(context.Background(), 1, time.Minute)
	second, doneSecond := s.begin(context.Background(), 1, time.Minute)
	defer doneSecond()

	if first.Err() == nil {
		t.Fatal("first must be cancelled")
	}
	if second.Err() != nil {
		t.Fatal("second must stay alive")
	}
	doneFirst()
	if second.Err() != nil {
		t.Fatal("finishing the old query must not touch the new one")
	}
}

func inlineTestBot() *Bot {
	cfg := &config.Config{
		MediaPublicURL:    "https://m.example.com",
		OriginalPublicURL: "https://o.example.com",
		MediaLinkTTL:      10 * time.Minute,
		OriginalLinkTTL:   0,
		InlineVideoMaxMB:  20,
	}
	return &Bot{cfg: cfg, signer: medialink.NewSigner(bytes.Repeat([]byte{9}, 32), nil, medialink.DefaultBucket)}
}

func TestInlineResults(t *testing.T) {
	const id = "0b6f3c5e-1a2d-4c8e-9f10-aabbccddeeff"
	assets := []immich.SearchAsset{
		{ID: id, Type: "IMAGE", OriginalFileName: "a.jpg"},
		{ID: id, Type: "VIDEO", OriginalFileName: "small.mp4", MimeType: "video/mp4", FileSize: 5 << 20, DurationMs: 65000},
		{ID: id, Type: "VIDEO", OriginalFileName: "big.mp4", MimeType: "video/mp4", FileSize: 90 << 20},
		{ID: id, Type: "VIDEO", OriginalFileName: "nosize.mp4", MimeType: "video/mp4"},
		{ID: id, Type: "VIDEO", OriginalFileName: "hevc.mkv", MimeType: "video/x-matroska", FileSize: 1 << 20},
		{ID: id, Type: "IMAGE", IsTrashed: true},
		{ID: id, Type: "AUDIO"},
		{ID: "../etc", Type: "IMAGE"},
	}
	res := inlineTestBot().inlineResults(i18n.Default(), 7, assets, time.Now())
	if len(res) != 5 {
		t.Fatalf("got %d results", len(res))
	}

	photo, ok := res[0].(*models.InlineQueryResultPhoto)
	if !ok || !strings.HasPrefix(photo.PhotoURL, "https://m.example.com/m/") || !strings.HasSuffix(photo.PhotoURL, ".jpg") ||
		!strings.HasSuffix(photo.ThumbnailURL, ".jpg") || photo.PhotoURL == photo.ThumbnailURL {
		t.Fatalf("photo: %+v", photo)
	}
	btn := photo.ReplyMarkup.(*models.InlineKeyboardMarkup).InlineKeyboard[0][0]
	if !strings.HasPrefix(btn.URL, "https://o.example.com/o/") {
		t.Errorf("original url %q", btn.URL)
	}

	video, ok := res[1].(*models.InlineQueryResultVideo)
	if !ok || video.MimeType != "video/mp4" || !strings.HasSuffix(video.VideoURL, ".mp4") || video.VideoDuration != 65 || video.Title == "" {
		t.Fatalf("video: %+v", res[1])
	}

	for i := 2; i < 5; i++ {
		p, ok := res[i].(*models.InlineQueryResultPhoto)
		if !ok || p.Caption == "" {
			t.Errorf("result %d must be a photo tile with a caption: %+v", i, res[i])
		}
	}
}
