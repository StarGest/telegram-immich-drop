package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/idgen"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func (t *Bot) handleText(ctx context.Context, msg *models.Message) {
	text := strings.TrimSpace(msg.Text)
	command, payload := splitCommand(text)

	if command == "/start" {
		t.handleStart(ctx, msg, payload)
		return
	}

	user, ok := t.gate(ctx, msg)
	if !ok {
		return
	}
	l := t.loc(*user)

	isCommand := strings.HasPrefix(text, "/")
	if isCommand {
		t.deleteInputMessage(ctx, msg)
	}

	pending, hasPending, err := t.db.PendingInput(ctx, user.TgID, time.Now())
	if err != nil {
		t.logger.Error("get pending input failed", "tg_id", user.TgID, "err", err)
	}
	if hasPending && isCommand {
		t.dropPending(ctx, msg.Chat.ID, pending)
	}
	if hasPending && !isCommand {
		t.handlePendingInput(ctx, msg, *user, pending)
		return
	}

	if !isCommand {
		if t.handleFaceText(ctx, msg, *user) {
			return
		}
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.send_media"))
		return
	}

	switch command {
	case "/settings":
		t.sendSettings(ctx, msg.Chat.ID, *user)
	case "/help":
		t.sendHelp(ctx, msg.Chat.ID, *user)
	case "/status":
		t.handleStatus(ctx, msg, *user)
	case "/albums":
		t.handleAlbumsCommand(ctx, msg, *user)
	case "/search":
		t.handleSearch(ctx, msg, *user, payload, nil)
	case "/face":
		t.handleFaceCommand(ctx, msg, *user)
	case "/forget":
		t.handleForgetAsk(ctx, msg, *user)
	case "/allow":
		t.handleSetAccess(ctx, l, msg, payload, true)
	case "/deny":
		t.handleSetAccess(ctx, l, msg, payload, false)
	case "/users":
		t.handleUsers(ctx, l, msg)
	case "/invite":
		t.handleInvite(ctx, l, msg)
	case "/gpx":
		if !t.cfg.Debug {
			t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.unknown_command"))
			return
		}
		t.handleGPXCommand(ctx, msg, *user)
	default:
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.unknown_command"))
	}
}

func (t *Bot) handleStart(ctx context.Context, msg *models.Message, payload string) {
	t.deleteInputMessage(ctx, msg)
	from := msg.From
	user, err := t.db.EnsureUser(ctx, from.ID, from.Username)
	if err != nil {
		t.logger.Error("ensure user failed", "tg_id", from.ID, "err", err)
		t.sendText(ctx, msg.Chat.ID, i18n.Default().T("handlers.internal_error"))
		return
	}
	l := t.loc(user)

	if pending, ok, err := t.db.PendingInput(ctx, from.ID, time.Now()); err == nil && ok {
		t.dropPending(ctx, msg.Chat.ID, pending)
	}

	if strings.HasPrefix(payload, "inv_") {
		token := strings.TrimPrefix(payload, "inv_")
		used, err := t.db.UseInvite(ctx, token, from.ID, time.Now().Unix())
		switch {
		case err != nil:
			t.logger.Error("use invite failed", "err", err)
			t.sendText(ctx, msg.Chat.ID, l.T("handlers.invite_activate_failed"))
		case used:
			if err := t.db.SetAllowed(ctx, from.ID, true); err != nil {
				t.logger.Error("set allowed failed", "err", err)
			}
			t.sendText(ctx, msg.Chat.ID, l.T("handlers.invite_ok"))
		default:
			t.sendText(ctx, msg.Chat.ID, l.T("handlers.invite_invalid"))
		}

		if reloaded, ok, err := t.db.User(ctx, from.ID); err == nil && ok {
			user = reloaded
		}
	}

	if t.cfg.IsAdmin(from.ID) && !user.IsAllowed {
		if err := t.db.SetAllowed(ctx, from.ID, true); err == nil {
			user.IsAllowed = true
		}
	}

	if !user.IsAllowed {
		t.sendText(ctx, msg.Chat.ID, accessDeniedText(l, from.ID))
		return
	}

	if user.ImmichAPIKeyEnc == "" {
		if err := t.setUserCommands(ctx, user); err != nil {
			t.logger.Warn("set user commands failed", "tg_id", user.TgID, "err", err)
		}
		t.askAPIKey(ctx, l, msg.Chat.ID, user.TgID)
		return
	}

	t.sendHelp(ctx, msg.Chat.ID, user)
}

func (t *Bot) dropPending(ctx context.Context, chatID int64, pending db.PendingInput) {
	// upload card keeps its own prompt, a command must not cancel it
	if pending.BatchID != nil {
		return
	}
	t.clearPending(ctx, pending.TgID)
	if pending.PromptMessageID == nil {
		return
	}
	t.deleteInputMessage(ctx, &models.Message{
		ID:   int(*pending.PromptMessageID),
		Chat: models.Chat{ID: chatID},
	})
}

func (t *Bot) handlePendingInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) {
	l := t.loc(user)
	switch pending.Kind {
	case db.PendingImmichKey:
		t.saveImmichKey(ctx, msg, user)
	case db.PendingPeriodName:
		t.createPeriodAlbumFromInput(ctx, msg, user)
	case db.PendingPeriodDur:
		t.applyPeriodDurationInput(ctx, msg, user)
	case db.PendingSearch:
		t.applySearchInput(ctx, msg, user, pending)
	case db.PendingGPXRange:
		t.applyGPXRangeInput(ctx, msg, user)
	default:
		if t.handleAlbumPendingInput(ctx, msg, user, pending) {
			return
		}
		if t.handleBatchPendingInput(ctx, msg, user, pending) {
			return
		}
		if err := t.db.ClearPendingInput(ctx, user.TgID); err != nil {
			t.logger.Warn("clear pending failed", "err", err)
		}
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.input_cancelled"))
	}
}

func (t *Bot) askAPIKey(ctx context.Context, l *i18n.Locale, chatID any, tgID int64) {
	prompt := t.sendMarkup(ctx, chatID, askAPIKeyText(l), cancelKeyboard(l, "set:cancel"))

	pending := db.PendingInput{
		TgID:      tgID,
		Kind:      db.PendingImmichKey,
		ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix(),
	}
	if prompt != nil {
		id := int64(prompt.ID)
		pending.PromptMessageID = &id
	}
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set pending input failed", "tg_id", tgID, "err", err)
	}
}

func (t *Bot) saveImmichKey(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	key := strings.TrimSpace(msg.Text)

	// read it before the network calls, an expired pending is gone by the end
	promptPending, hasPrompt, err := t.db.PendingInput(ctx, user.TgID, time.Now())
	if err != nil {
		t.logger.Warn("read pending failed", "tg_id", user.TgID, "err", err)
	}

	if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
		ChatID:    msg.Chat.ID,
		MessageID: msg.ID,
	}); err != nil {
		t.logger.Warn("delete key message failed", "tg_id", user.TgID, "err", err)
	}

	if key == "" || strings.ContainsAny(key, " \n\t") {
		t.keyRejected(ctx, l, msg.Chat.ID, user, l.T("handlers.key_format"))
		return
	}

	info, err := t.immich.WithKey(key).ValidateKey(ctx)
	switch {
	case errors.Is(err, immich.ErrUnauthorized):
		t.keyRejected(ctx, l, msg.Chat.ID, user, invalidKeyText(l))
		return
	case err != nil:
		t.logger.Error("validate immich key failed", "tg_id", user.TgID, "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.immich_unreachable"))
		return
	}

	encrypted, err := t.cipher.Encrypt(key)
	if err != nil {
		t.logger.Error("encrypt immich key failed", "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.key_internal_error"))
		return
	}

	if err := t.db.SetImmichKey(ctx, user.TgID, encrypted, info.DisplayName()); err != nil {
		t.logger.Error("save immich key failed", "tg_id", user.TgID, "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.key_save_failed"))
		return
	}
	if err := t.db.SetImmichUserID(ctx, user.TgID, info.ID); err != nil {
		t.logger.Warn("save immich user id failed", "tg_id", user.TgID, "err", err)
	}
	// the prompt is done once the key is in
	if hasPrompt {
		t.dropPending(ctx, msg.Chat.ID, promptPending)
	} else if err := t.db.ClearPendingInput(ctx, user.TgID); err != nil {
		t.logger.Warn("clear pending failed", "err", err)
	}
	if err := t.db.ClearKeyTries(ctx, user.TgID); err != nil {
		t.logger.Warn("clear key tries failed", "tg_id", user.TgID, "err", err)
	}

	user.ImmichAPIKeyEnc = encrypted
	user.ImmichUserID = info.ID
	user.ImmichUserName = info.DisplayName()

	if err := t.setUserCommands(ctx, user); err != nil {
		t.logger.Warn("set user commands failed", "tg_id", user.TgID, "err", err)
	}

	permissionWarning := ""
	if perms, permErr := t.immich.WithKey(key).APIKeyPermissions(ctx); permErr == nil {
		if missing := immich.MissingPermissions(perms); len(missing) > 0 {
			permissionWarning = l.T("handlers.missing_permissions", esc(strings.Join(missing, ", ")))
		}
	}

	if permissionWarning == "" {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.key_accepted"))
	} else {
		// the list of missing rights stays until the user fixes the key
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.key_accepted")+permissionWarning)
	}
	t.sendHelp(ctx, msg.Chat.ID, user)
}

func (t *Bot) sendHelp(ctx context.Context, chatID any, user db.User) {
	l := t.loc(user)
	t.sendMarkup(ctx, chatID, helpTextFor(l, t.username, t.cfg.IsAdmin(user.TgID), t.cfg.Debug), closeKeyboard(l))
}

func (t *Bot) sendSettings(ctx context.Context, chatID any, user db.User) *models.Message {
	return t.sendMarkup(ctx, chatID, t.settingsText(user), t.settingsKeyboard(user))
}

func (t *Bot) trackerURL(token string) string {
	return strings.TrimRight(t.cfg.PublicURL, "/") + "/" + token
}

func (t *Bot) handleStatus(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	last, ok, err := t.db.LastLocation(ctx, user.TgID)
	if err != nil {
		t.logger.Error("last location failed", "tg_id", user.TgID, "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.status_failed"))
		return
	}
	var lastPtr *db.Location
	if ok {
		lastPtr = &last
	}

	var lastBatchPtr *db.Batch
	if batch, found, err := t.db.LatestBatch(ctx, user.TgID); err == nil && found {
		lastBatchPtr = &batch
	}

	t.sendMarkup(ctx, msg.Chat.ID, statusText(l, user, lastPtr, lastBatchPtr, time.Now()), closeKeyboard(l))
}

func (t *Bot) handleForgetAsk(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	keyboard := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: l.T("handlers.btn_forget_yes"), CallbackData: "forget:yes"},
		{Text: l.T("handlers.btn_cancel"), CallbackData: "forget:no"},
	}}}
	t.sendMarkup(ctx, msg.Chat.ID,
		l.T("handlers.forget_ask"),
		keyboard)
}

func (t *Bot) handleSetAccess(ctx context.Context, l *i18n.Locale, msg *models.Message, payload string, allow bool) {
	if !t.cfg.IsAdmin(msg.From.ID) {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.admin_only"))
		return
	}

	raw := strings.Fields(payload)
	if len(raw) == 0 {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.access_format"))
		return
	}
	target, err := strconv.ParseInt(raw[0], 10, 64)
	if err != nil {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.id_not_number"))
		return
	}

	if _, err := t.db.EnsureUser(ctx, target, ""); err != nil {
		t.logger.Error("ensure target user failed", "tg_id", target, "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.user_not_found"))
		return
	}
	if err := t.db.SetAllowed(ctx, target, allow); err != nil {
		t.logger.Error("set allowed failed", "tg_id", target, "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.access_change_failed"))
		return
	}

	if allow {
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.access_granted", target))
	} else {
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.access_revoked", target))
	}
}

func (t *Bot) handleUsers(ctx context.Context, l *i18n.Locale, msg *models.Message) {
	if !t.cfg.IsAdmin(msg.From.ID) {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.admin_only"))
		return
	}

	users, err := t.db.ListUsers(ctx)
	if err != nil {
		t.logger.Error("list users failed", "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.users_list_failed"))
		return
	}

	var b strings.Builder
	b.WriteString(l.T("handlers.users_title"))
	if len(users) == 0 {
		b.WriteString("<blockquote>" + l.T("handlers.users_empty") + "</blockquote>")
		t.sendMarkup(ctx, msg.Chat.ID, b.String(), closeKeyboard(l))
		return
	}

	b.WriteString("<blockquote expandable>")
	for i, u := range users {
		status := "🚫"
		if u.IsAllowed {
			status = "✅"
		}
		key := "-"
		if u.ImmichAPIKeyEnc != "" {
			key = "Immich"
		}
		name := u.Username
		if name != "" {
			name = "@" + esc(name)
		}
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fmt.Sprintf("%s <code>%d</code> %s · %s", status, u.TgID, name, key))
	}
	b.WriteString("</blockquote>\n\n")
	b.WriteString(l.T("handlers.users_hint"))
	t.sendMarkup(ctx, msg.Chat.ID, b.String(), closeKeyboard(l))
}

func (t *Bot) handleInvite(ctx context.Context, l *i18n.Locale, msg *models.Message) {
	if !t.cfg.IsAdmin(msg.From.ID) {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.admin_only"))
		return
	}

	token, err := idgen.Hex(16)
	if err != nil {
		t.logger.Error("generate invite failed", "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.invite_create_failed"))
		return
	}

	expiresAt := time.Now().Add(24 * time.Hour).Unix()
	if err := t.db.CreateInvite(ctx, token, msg.From.ID, expiresAt); err != nil {
		t.logger.Error("create invite failed", "err", err)
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("handlers.invite_create_failed"))
		return
	}

	link := fmt.Sprintf("https://t.me/%s?start=inv_%s", t.username, token)
	t.sendMarkup(ctx, msg.Chat.ID, l.T("handlers.invite_link", esc(link)), closeKeyboard(l))
}

func (t *Bot) handleLocation(ctx context.Context, msg *models.Message, edited bool) {
	user, ok := t.gate(ctx, msg)
	if !ok {
		return
	}
	if msg.Location == nil {
		return
	}
	l := t.loc(*user)

	pending, hasPending, err := t.db.PendingInput(ctx, user.TgID, time.Now())
	if err != nil {
		t.logger.Error("location pending input", "tg_id", user.TgID, "err", err)
		return
	}
	if hasPending && pending.Kind == db.PendingSearch && !edited && msg.Location.LivePeriod == 0 {
		t.applySearchInput(ctx, msg, *user, pending)
		return
	}
	if hasPending && pending.Kind == db.PendingGeoText && pending.BatchID != nil {
		if batch, found, loadErr := t.db.BatchByID(ctx, *pending.BatchID); loadErr == nil && found {
			t.applyGeoCoordinates(ctx, msg.Chat.ID, *user, batch,
				msg.Location.Latitude, msg.Location.Longitude, rootManualLocation)
			t.finishInput(ctx, msg, *user, batch)
			return
		}
	}

	ts := int64(msg.Date)
	if edited && msg.EditDate > 0 {
		ts = int64(msg.EditDate)
	}
	at := time.Unix(ts, 0).UTC()

	lat, lon := msg.Location.Latitude, msg.Location.Longitude
	tzName, offset := t.tz.Resolve(lat, lon, at)

	var accuracy *float64
	if msg.Location.HorizontalAccuracy > 0 {
		acc := msg.Location.HorizontalAccuracy
		accuracy = &acc
	}

	if _, err := t.db.InsertLocation(ctx, db.Location{
		TgID:           user.TgID,
		Source:         db.SourceTelegram,
		Timestamp:      ts,
		LocalTimestamp: ts + int64(offset),
		TzName:         tzName,
		Lat:            lat,
		Lon:            lon,
		Accuracy:       accuracy,
	}); err != nil {
		t.logger.Error("insert telegram location failed", "tg_id", user.TgID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.point_save_failed"))
		return
	}

	if !edited {
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.point_saved"))
	}
}
