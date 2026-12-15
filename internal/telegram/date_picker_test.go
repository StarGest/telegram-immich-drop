package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestQueryParts(t *testing.T) {
	parts := queryParts("Москва, Красная площадь, 1")
	if len(parts) == 0 {
		t.Fatal("no parts")
	}
	if parts[0] != "Москва, Красная площадь" {
		t.Errorf("first part = %q", parts[0])
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			t.Error("empty part")
		}
		if p == "Москва, Красная площадь, 1" {
			t.Error("full query must not repeat")
		}
	}
	if len(parts) > 6 {
		t.Errorf("parts = %d, want <= 6", len(parts))
	}
}

func TestQueryPartsSingleWord(t *testing.T) {
	if parts := queryParts("Москва"); len(parts) != 0 {
		t.Errorf("parts = %v, want none", parts)
	}
	if parts := queryParts("   "); len(parts) != 0 {
		t.Errorf("blank parts = %v", parts)
	}
}

func TestQuickDateKeyboard(t *testing.T) {
	batch := db.Batch{BatchID: 42, Timezone: "Europe/Moscow"}

	loc := batchLoc(batch)
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	kb := quickDateKeyboard(i18n.Default(), batch)
	var all []string
	for _, row := range kb.InlineKeyboard {
		for _, btn := range row {
			all = append(all, btn.Text)
		}
	}
	joined := strings.Join(all, "|")

	for _, want := range []string{"Сегодня", "Вчера", "Позавчера", "✏️ Ввести вручную", "❌ Отмена"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing button %q in %s", want, joined)
		}
	}
	for _, offset := range []int{3, 7} {
		stamp := today.AddDate(0, 0, -offset).Format("02.01.2006")
		if !strings.Contains(joined, stamp) {
			t.Errorf("missing date %s in %s", stamp, joined)
		}
	}

	first := kb.InlineKeyboard[0][0]
	if first.CallbackData != "b:42:dt:"+today.Format("2006-01-02") {
		t.Errorf("callback = %q", first.CallbackData)
	}
}

func TestHourAndMinuteKeyboards(t *testing.T) {
	hours := hourKeyboard(i18n.Default(), 7, "2026-12-01")
	var count int
	for _, row := range hours.InlineKeyboard {
		for _, btn := range row {
			if strings.Contains(btn.CallbackData, ":dh:") {
				count++
			}
		}
	}
	if count != 24 {
		t.Errorf("hours = %d, want 24", count)
	}
	if hours.InlineKeyboard[0][0].CallbackData != "b:7:dh:2026-12-01:00" {
		t.Errorf("first hour callback = %q", hours.InlineKeyboard[0][0].CallbackData)
	}

	minutes := minuteKeyboard(i18n.Default(), 7, "2026-12-01", 14)
	count = 0
	for _, row := range minutes.InlineKeyboard {
		for _, btn := range row {
			if strings.Contains(btn.CallbackData, ":dm:") {
				count++
			}
		}
	}
	if count != 12 {
		t.Errorf("minutes = %d, want 12", count)
	}
	if minutes.InlineKeyboard[0][0].CallbackData != "b:7:dm:2026-12-01:14:00" {
		t.Errorf("first minute callback = %q", minutes.InlineKeyboard[0][0].CallbackData)
	}
}

func TestHumanDate(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Skip("no tz data")
	}
	if got := humanDate(i18n.Default(), "2026-12-07", loc); got != "07.12.2026, пн" {
		t.Errorf("humanDate = %q", got)
	}
	if got := humanDate(i18n.Default(), "bad", loc); got != "bad" {
		t.Errorf("humanDate bad = %q", got)
	}
}
