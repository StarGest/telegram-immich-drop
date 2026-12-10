package telegram

import (
	"strings"
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestHelpTextFillsBotUsername(t *testing.T) {
	for _, code := range []string{"en", "ru"} {
		l := i18n.Get(code)
		if l == nil {
			t.Fatalf("locale %s is not loaded", code)
		}
		for _, admin := range []bool{false, true} {
			text := helpTextFor(l, "my_bot", admin, true)
			if strings.Contains(text, "%!") {
				t.Errorf("%s admin=%v: broken format verbs in help: %s", code, admin, text)
			}
			if !strings.Contains(text, "@my_bot") {
				t.Errorf("%s admin=%v: help has no bot username", code, admin)
			}
		}
	}
}
