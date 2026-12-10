package telegram

import (
	"context"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

const (
	// a typo loop and a brute force both end here
	keyTries = 10
	keyMute  = 12 * time.Hour
)

// muted reports a chat that burned through the key attempts; it gets silence until the timer runs out
func (t *Bot) muted(ctx context.Context, tgID int64) bool {
	k, err := t.db.KeyTries(ctx, tgID)
	if err != nil {
		t.logger.Error("read key tries failed", "tg_id", tgID, "err", err)
		return false
	}
	switch {
	case k.LockedUntil > time.Now().Unix():
		return true
	case k.LockedUntil > 0:
		// the mute ran out, the streak starts over, otherwise one more typo would mute again
		if err := t.db.ClearKeyTries(ctx, tgID); err != nil {
			t.logger.Warn("clear expired mute failed", "tg_id", tgID, "err", err)
		}
	}
	return false
}

// everything except /start stays behind a working key, a key attempt is the only text a user without one gets through
func (t *Bot) gate(ctx context.Context, msg *models.Message) (*db.User, bool) {
	user, ok := t.authorize(ctx, msg)
	if !ok {
		return nil, false
	}
	if user.ImmichAPIKeyEnc != "" {
		return user, true
	}

	l := t.loc(*user)
	switch {
	case msg.Text == "":
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.need_key"))
	case strings.HasPrefix(strings.TrimSpace(msg.Text), "/"):
		t.deleteInputMessage(ctx, msg)
		t.askAPIKey(ctx, l, msg.Chat.ID, user.TgID)
	default:
		t.saveImmichKey(ctx, msg, *user)
	}
	return nil, false
}

// keyRejected counts a bad key, the streak ends the chat for keyMute; a user who already has a key is not counted
func (t *Bot) keyRejected(ctx context.Context, l *i18n.Locale, chatID any, user db.User, text string) {
	if user.ImmichAPIKeyEnc != "" {
		t.sendEphemeral(ctx, chatID, text)
		return
	}
	fails, err := t.db.BumpKeyFail(ctx, user.TgID)
	if err != nil {
		t.logger.Error("bump key fail failed", "tg_id", user.TgID, "err", err)
		t.sendEphemeral(ctx, chatID, text)
		return
	}
	if fails < keyTries {
		t.sendEphemeral(ctx, chatID, text+l.T("handlers.key_tries_left", keyTries-fails))
		return
	}
	if err := t.db.LockKey(ctx, user.TgID, time.Now().Add(keyMute).Unix()); err != nil {
		t.logger.Error("lock key failed", "tg_id", user.TgID, "err", err)
	}
	t.sendText(ctx, chatID, l.T("handlers.key_muted"))
}
