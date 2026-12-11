package telegram

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

func (t *Bot) handleCallback(ctx context.Context, cq *models.CallbackQuery) {
	answer := ""
	defer func() {
		params := &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID}
		if answer != "" {
			params.Text = answer
		}
		if _, err := t.api.AnswerCallbackQuery(ctx, params); err != nil {
			t.logger.Debug("answer callback failed", "err", err)
		}
	}()

	user, err := t.db.EnsureUser(ctx, cq.From.ID, cq.From.Username)
	if err != nil {
		t.logger.Error("ensure user failed", "tg_id", cq.From.ID, "err", err)
		answer = i18n.Default().T("cb.internal_error")
		return
	}
	l := t.loc(user)
	if !user.IsAllowed && !t.cfg.IsAdmin(cq.From.ID) {
		answer = l.T("cb.no_access")
		return
	}
	if user.ImmichAPIKeyEnc == "" && cq.Data != "set:cancel" {
		answer = l.T("handlers.need_key")
		return
	}

	prefix, rest, _ := strings.Cut(cq.Data, ":")
	switch prefix {
	case "set":
		t.handleSettingsCallback(ctx, cq, user, rest)
	case "x":
		t.closeCard(ctx, cq.Message.Message)
	case "forget":
		answer = t.handleForgetCallback(ctx, cq, user, rest)
	case "b":
		t.handleBatchCallback(ctx, cq, user, rest, &answer)
	case "al":
		t.handleAlbumCallback(ctx, cq, user, rest)
	case "am":
		t.handleAlbumManagerCallback(ctx, cq, user, rest)
	case "s":
		t.handleSearchCallback(ctx, cq, user, rest)
	case "f":
		t.handleFaceCallback(ctx, cq, user, rest, &answer)
	case "gpx":
		if t.cfg.Debug {
			t.handleGPXCallback(ctx, cq, user, rest)
		}
	default:
		answer = l.T("cb.unknown_action")
	}
}

func (t *Bot) handleSettingsCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) {
	l := t.loc(user)
	if provider, ok := strings.CutPrefix(action, "map:"); ok {
		t.setMapProvider(ctx, cq, user, provider)
		return
	}

	if code, ok := strings.CutPrefix(action, "lang:"); ok {
		t.setLang(ctx, cq, user, code)
		return
	}

	if limit, ok := strings.CutPrefix(action, "searchset:"); ok {
		t.setSearchLimit(ctx, cq, user, limit)
		return
	}

	if hours, ok := strings.CutPrefix(action, "trackerset:"); ok {
		t.setTrackerWindow(ctx, cq, user, hours)
		return
	}

	if hours, ok := strings.CutPrefix(action, "geoset:"); ok {
		t.setGeoWindow(ctx, cq, user, hours)
		return
	}

	if raw, ok := strings.CutPrefix(action, "photoset:"); ok {
		t.setPhotoGeo(ctx, cq, user, raw)
		return
	}

	if t.handlePeriodCallback(ctx, cq, user, action) {
		return
	}

	switch action {
	case "key":
		t.askAPIKey(ctx, l, t.chatIDOf(cq), user.TgID)

	case "rotate":
		t.editMessage(ctx, cq, rotateConfirmText(l), rotateConfirmKeyboard(l))

	case "rotate_yes":
		token, err := t.db.RotateTrackerToken(ctx, user.TgID)
		if err != nil {
			t.logger.Error("rotate tracker token failed", "tg_id", user.TgID, "err", err)
			t.editMessage(ctx, cq, l.T("cb.rotate_failed"), nil)
			return
		}
		user.TrackerToken = token
		t.editMessage(ctx, cq,
			l.T("cb.rotate_done")+
				t.settingsText(user), t.settingsKeyboard(user))

	case "map":
		t.editMessage(ctx, cq, l.T("cb.map_pick"), mapKeyboard(l))

	case "lang":
		t.editMessage(ctx, cq, l.T("texts.lang_menu", esc(l.Name), esc(i18n.Default().Name)), langKeyboard(l, user))

	case "search":
		t.editMessage(ctx, cq, l.T("cb.search_pick"), searchLimitKeyboard(l, user))

	case "tracker":
		t.editMessage(ctx, cq, t.trackerWindowText(user), trackerWindowKeyboard(l, user))

	case "geo":
		t.editMessage(ctx, cq, t.geoWindowText(user), geoWindowKeyboard(l, user))

	case "photo":
		t.editMessage(ctx, cq, t.photoGeoText(user), photoGeoKeyboard(l, t.photoWindow(user), t.photoRadius(user)))

	case "back":
		t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))

	case "guide_traccar", "guide_owntracks":
		text := l.T("texts."+action, esc(t.trackerURL(user.TrackerToken)))
		t.editMessage(ctx, cq, text, backKeyboard(l))

	case "guide_telegram":
		t.editMessage(ctx, cq, l.T("texts.guide_telegram"), backKeyboard(l))

	case "cancel":
		if err := t.db.ClearPendingInput(ctx, user.TgID); err != nil {
			t.logger.Warn("clear pending failed", "err", err)
		}
		t.editMessage(ctx, cq, l.T("cb.cancelled_settings"), nil)
	}
}

func searchLimitKeyboard(l *i18n.Locale, user db.User) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, 4)
	for _, limit := range []int{5, 10, 20, 30} {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         l.T("cb.results_n", limit),
			CallbackData: fmt.Sprintf("set:searchset:%d", limit),
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{
		Text: l.T("cb.btn_back"), CallbackData: "set:back",
	}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) setSearchLimit(ctx context.Context, cq *models.CallbackQuery, user db.User, raw string) {
	l := t.loc(user)
	limit, err := strconv.Atoi(raw)
	if err != nil || (limit != 5 && limit != 10 && limit != 20 && limit != 30) {
		return
	}
	if err := t.db.SetSearchLimit(ctx, user.TgID, limit); err != nil {
		t.logger.Error("set search limit failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("cb.save_failed"), nil)
		return
	}
	user.SearchLimit = limit
	t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))
}

func (t *Bot) trackerWindowText(user db.User) string {
	l := t.loc(user)
	return l.T("cb.tracker_window_text", windowLabel(l, t.trackerWindow(user)),
		windowLabel(l, int(t.cfg.TrackerMatchWindow/time.Minute)))
}

func trackerWindowOptions() []int {
	opts := make([]int, 0, 16)
	for m := 10; m < 60; m += 10 {
		opts = append(opts, m)
	}
	for m := 60; m <= 360; m += 30 {
		opts = append(opts, m)
	}
	return opts
}

func geoWindowOptions() []int {
	opts := make([]int, 0, 26)
	for h := 1; h <= 12; h++ {
		opts = append(opts, h)
	}
	for h := 14; h <= 24; h += 2 {
		opts = append(opts, h)
	}
	for h := 27; h <= 48; h += 3 {
		opts = append(opts, h)
	}
	return opts
}

func optionRows(values []int, perRow int, mk func(int) models.InlineKeyboardButton) [][]models.InlineKeyboardButton {
	rows := make([][]models.InlineKeyboardButton, 0, (len(values)+perRow-1)/perRow)
	for i, v := range values {
		if i%perRow == 0 {
			rows = append(rows, make([]models.InlineKeyboardButton, 0, perRow))
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], mk(v))
	}
	return rows
}

func trackerWindowKeyboard(l *i18n.Locale, _ db.User) *models.InlineKeyboardMarkup {
	rows := optionRows(trackerWindowOptions(), 4, func(minutes int) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{
			Text:         windowLabel(l, minutes),
			CallbackData: fmt.Sprintf("set:trackerset:%d", minutes),
		}
	})
	rows = append(rows, []models.InlineKeyboardButton{{
		Text: l.T("cb.btn_back"), CallbackData: "set:back",
	}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) setTrackerWindow(ctx context.Context, cq *models.CallbackQuery, user db.User, raw string) {
	l := t.loc(user)
	minutes, err := strconv.Atoi(raw)
	if err != nil || !slices.Contains(trackerWindowOptions(), minutes) {
		return
	}
	if err := t.db.SetTrackerWindowMinutes(ctx, user.TgID, minutes); err != nil {
		t.logger.Error("set tracker window failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("cb.save_failed"), nil)
		return
	}
	user.TrackerWindowMinutes = minutes
	t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))
}

func (t *Bot) geoWindowText(user db.User) string {
	l := t.loc(user)
	return l.T("cb.geo_window_text", t.geoWindow(user), int(t.cfg.BatchGeoFallbackWindow/time.Hour))
}

func geoWindowKeyboard(l *i18n.Locale, _ db.User) *models.InlineKeyboardMarkup {
	rows := optionRows(geoWindowOptions(), 4, func(hours int) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{
			Text:         l.T("cb.hours_n", hours),
			CallbackData: fmt.Sprintf("set:geoset:%d", hours),
		}
	})
	rows = append(rows, []models.InlineKeyboardButton{{
		Text: l.T("cb.btn_back"), CallbackData: "set:back",
	}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) setGeoWindow(ctx context.Context, cq *models.CallbackQuery, user db.User, raw string) {
	l := t.loc(user)
	hours, err := strconv.Atoi(raw)
	if err != nil || !slices.Contains(geoWindowOptions(), hours) {
		return
	}
	if err := t.db.SetGeoWindowHours(ctx, user.TgID, hours); err != nil {
		t.logger.Error("set geo window failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("cb.save_failed"), nil)
		return
	}
	user.GeoWindowHours = hours
	t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))
}

func mapKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, len(maps.All(l))+1)
	for _, p := range maps.All(l) {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         p.Label,
			CallbackData: "set:map:" + p.ID,
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{
		Text: l.T("cb.btn_back"), CallbackData: "set:back",
	}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// "-" goes back to BOT_LANG, an empty code would not survive the callback split
const langDefault = "-"

func langKeyboard(l *i18n.Locale, user db.User) *models.InlineKeyboardMarkup {
	mark := func(on bool, text string) string {
		if on {
			return "✅ " + text
		}
		return text
	}
	rows := [][]models.InlineKeyboardButton{{{
		Text:         mark(user.Lang == "", l.T("texts.btn_lang_default", i18n.Default().Name)),
		CallbackData: "set:lang:" + langDefault,
	}}}
	for _, loc := range i18n.Available() {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         mark(user.Lang == loc.Code, loc.Name),
			CallbackData: "set:lang:" + loc.Code,
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: l.T("cb.btn_back"), CallbackData: "set:back"}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) setLang(ctx context.Context, cq *models.CallbackQuery, user db.User, code string) {
	if code == langDefault {
		code = ""
	}
	// the button may come from a file that was removed since the menu was shown
	if code != "" && !i18n.Has(code) {
		t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))
		return
	}
	if err := t.db.SetLang(ctx, user.TgID, code); err != nil {
		t.logger.Error("set lang failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, t.loc(user).T("cb.save_failed"), nil)
		return
	}
	user.Lang = code
	if err := t.setUserCommands(ctx, user); err != nil {
		t.logger.Warn("set user commands failed", "tg_id", user.TgID, "err", err)
	}
	t.editMessage(ctx, cq, t.loc(user).T("texts.lang_changed")+t.settingsText(user), t.settingsKeyboard(user))
}

func (t *Bot) setMapProvider(ctx context.Context, cq *models.CallbackQuery, user db.User, provider string) {
	l := t.loc(user)
	if !maps.Valid(provider) {
		return
	}
	if err := t.db.SetMapProvider(ctx, user.TgID, provider); err != nil {
		t.logger.Error("set map provider failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("cb.save_failed"), nil)
		return
	}
	user.MapProvider = provider
	t.editMessage(ctx, cq, t.settingsText(user), t.settingsKeyboard(user))
}

func (t *Bot) handleForgetCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) string {
	l := t.loc(user)
	t.deleteInputMessage(ctx, cq.Message.Message)
	if action != "yes" {
		return ""
	}

	deleted, err := t.db.DeleteUserLocations(ctx, user.TgID)
	if err != nil {
		t.logger.Error("delete locations failed", "tg_id", user.TgID, "err", err)
		return l.T("cb.forget_failed")
	}
	return l.T("cb.forget_done", deleted)
}

func (t *Bot) chatIDOf(cq *models.CallbackQuery) any {
	if cq.Message.Message != nil {
		return cq.Message.Message.Chat.ID
	}
	return cq.From.ID
}

func (t *Bot) editMessage(ctx context.Context, cq *models.CallbackQuery, text string, markup models.ReplyMarkup) {
	msg := cq.Message.Message
	if msg == nil {
		t.sendMarkup(ctx, cq.From.ID, text, markup)
		return
	}

	_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      msg.Chat.ID,
		MessageID:   msg.ID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,

		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil {
		t.logger.Warn("edit message failed", "err", err)
	}
}
