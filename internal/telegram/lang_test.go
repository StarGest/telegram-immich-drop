package telegram

import (
	"strings"
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestLangKeyboard(t *testing.T) {
	var data, texts []string
	for _, row := range langKeyboard(i18n.Default(), db.User{Lang: "en"}).InlineKeyboard {
		for _, btn := range row {
			data = append(data, btn.CallbackData)
			texts = append(texts, btn.Text)
		}
	}

	// one button per shipped file plus default and back
	want := []string{"set:lang:-", "set:lang:en", "set:lang:ru", "set:back"}
	if strings.Join(data, " ") != strings.Join(want, " ") {
		t.Errorf("buttons = %v", data)
	}
	if texts[1] != "✅ English" || texts[2] != "Русский" {
		t.Errorf("texts = %v", texts)
	}
	if !strings.Contains(texts[0], "Русский") || strings.HasPrefix(texts[0], "✅") {
		t.Errorf("default button = %q", texts[0])
	}
}

func TestUserLocale(t *testing.T) {
	b, _ := newTestBot(t)
	if got := b.loc(db.User{}).Code; got != "ru" {
		t.Errorf("no choice must give BOT_LANG, got %s", got)
	}
	if got := b.loc(db.User{Lang: "en"}).T("card.geo_unknown"); got != "not determined" {
		t.Errorf("en text = %q", got)
	}
	if got := b.loc(db.User{Lang: "xx"}).Code; got != "ru" {
		t.Errorf("removed file must give BOT_LANG, got %s", got)
	}
}
