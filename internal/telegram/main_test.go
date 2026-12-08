package telegram

import (
	"os"
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestMain(m *testing.M) {
	if err := i18n.Load("../../locales", "ru"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
