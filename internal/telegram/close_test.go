package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func lastRow(k *models.InlineKeyboardMarkup) []models.InlineKeyboardButton {
	return k.InlineKeyboard[len(k.InlineKeyboard)-1]
}

func TestCloseRow(t *testing.T) {
	l := i18n.Default()
	if got := l.T("common.btn_close"); got == "" || got == "common.btn_close" {
		t.Fatalf("missing translation: %q", got)
	}

	row := closeRow(l)
	if len(row) != 1 || row[0].CallbackData != "x" || row[0].Text != l.T("common.btn_close") {
		t.Errorf("close row = %+v", row)
	}
}

func TestWithCloseAppends(t *testing.T) {
	l := i18n.Default()
	k := withClose(l, cancelKeyboard(l, "set:cancel"))
	if len(k.InlineKeyboard) != 2 {
		t.Fatalf("rows = %d", len(k.InlineKeyboard))
	}
	if got := lastRow(k); len(got) != 1 || got[0].CallbackData != "x" {
		t.Errorf("last row = %+v", got)
	}

	// nil markup must still give a usable keyboard
	if k := withClose(l, nil); len(k.InlineKeyboard) != 1 || k.InlineKeyboard[0][0].CallbackData != "x" {
		t.Errorf("nil markup = %+v", k)
	}
}

func TestCloseKeyboard(t *testing.T) {
	l := i18n.Default()
	k := closeKeyboard(l)
	if len(k.InlineKeyboard) != 1 || len(k.InlineKeyboard[0]) != 1 || k.InlineKeyboard[0][0].CallbackData != "x" {
		t.Errorf("keyboard = %+v", k)
	}
}

func TestSettingsKeyboardCloses(t *testing.T) {
	b, _ := newTestBot(t)
	k := b.settingsKeyboard(db.User{})
	if got := lastRow(k); len(got) != 1 || got[0].CallbackData != "x" {
		t.Errorf("settings last row = %+v", got)
	}
	// every other button stays a real action
	for _, row := range k.InlineKeyboard[:len(k.InlineKeyboard)-1] {
		for _, btn := range row {
			if btn.CallbackData == "x" {
				t.Errorf("close button in the middle: %+v", row)
			}
		}
	}
}

func TestGPXMenuCloses(t *testing.T) {
	l := i18n.Default()
	k := gpxMenuKeyboard(l)
	if got := lastRow(k); len(got) != 1 || got[0].CallbackData != "x" {
		t.Errorf("gpx last row = %+v", got)
	}
	// the menu keeps its own cancel action above the close button
	cancel := k.InlineKeyboard[len(k.InlineKeyboard)-2]
	if len(cancel) != 1 || cancel[0].CallbackData != "gpx:cancel" {
		t.Errorf("cancel row = %+v", cancel)
	}
}

func TestDropPending(t *testing.T) {
	ctx := context.Background()
	b, database := newTestBot(t)
	now := time.Now()

	for _, id := range []int64{1, 2} {
		if _, err := database.EnsureUser(ctx, id, ""); err != nil {
			t.Fatalf("ensure user %d: %v", id, err)
		}
	}

	// the upload card keeps its prompt, a command must not cancel it
	batch, _, err := database.CreateBatchIfAbsent(ctx, db.Batch{
		TgID:           1,
		ChatID:         1,
		Timezone:       "UTC",
		Status:         "collecting",
		LastActivityAt: now.Unix(),
	})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	batchID := batch.BatchID
	batchPrompt := db.PendingInput{
		TgID:      1,
		Kind:      db.PendingDate,
		BatchID:   &batchID,
		ExpiresAt: now.Add(time.Hour).Unix(),
	}
	if err := database.SetPendingInput(ctx, batchPrompt); err != nil {
		t.Fatal(err)
	}
	b.dropPending(ctx, 1, batchPrompt)
	if _, ok, err := database.PendingInput(ctx, 1, now); err != nil || !ok {
		t.Fatalf("batch prompt dropped: ok=%v err=%v", ok, err)
	}

	// a plain prompt goes away together with its message id
	plain := db.PendingInput{TgID: 2, Kind: db.PendingSearch, ExpiresAt: now.Add(time.Hour).Unix()}
	if err := database.SetPendingInput(ctx, plain); err != nil {
		t.Fatal(err)
	}
	b.dropPending(ctx, 2, plain)
	if _, ok, err := database.PendingInput(ctx, 2, now); err != nil || ok {
		t.Fatalf("plain prompt kept: ok=%v err=%v", ok, err)
	}
}
