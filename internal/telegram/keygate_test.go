package telegram

import (
	"strings"
	"testing"

	"github.com/StarGest/telegram-immich-drop/internal/config"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func TestUserMenuWithoutKey(t *testing.T) {
	b := &Bot{cfg: &config.Config{AdminIDs: map[int64]struct{}{}}}

	cmds := b.userCommands(db.User{TgID: 1})
	if len(cmds) != 1 || cmds[0].Command != "start" || cmds[0].Description == "" {
		t.Fatalf("keyless menu must hold start only: %v", cmds)
	}

	full := b.userCommands(db.User{TgID: 1, ImmichAPIKeyEnc: "x"})
	var names []string
	for _, c := range full {
		names = append(names, c.Command)
	}
	for _, want := range []string{"settings", "status", "albums", "search", "face", "help", "forget"} {
		if !strings.Contains(strings.Join(names, " "), want) {
			t.Errorf("menu with a key lacks %q: %v", want, names)
		}
	}
}

func TestAskKeyTextListsEveryPermission(t *testing.T) {
	got := askAPIKeyText(i18n.Get("ru"))
	if strings.Contains(got, "%s") {
		t.Errorf("placeholder left unfilled:\n%s", got)
	}
	for _, p := range immich.RequiredPermissions {
		if !strings.Contains(got, "<code>"+p+"</code>") {
			t.Errorf("permission %q is not listed", p)
		}
	}
	// every right on its own line, the old text packed them into a paragraph and the layout broke
	block := permissionList()
	if lines := strings.Split(block, "\n"); len(lines) != len(immich.RequiredPermissions) {
		t.Errorf("permission block has %d lines, want %d", len(lines), len(immich.RequiredPermissions))
	}
	for _, code := range []string{"ru", "en"} {
		for _, key := range []string{"handlers.key_tries_left", "handlers.key_muted", "handlers.need_key"} {
			l := i18n.Get(code)
			if l.T(key) == key || l.T(key) == "" {
				t.Errorf("%s: key %q missing", code, key)
			}
		}
	}
}
