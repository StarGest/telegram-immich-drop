package telegram

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

type periodOption struct {
	Code  string
	Label string
	Dur   time.Duration
}

func periodByCode(l *i18n.Locale, code string) (periodOption, bool) {
	switch {
	case code == "1mo":
		return periodOption{"1mo", l.T("period.opt_month"), 30 * 24 * time.Hour}, true
	case strings.HasSuffix(code, "h"):
		n, err := strconv.Atoi(strings.TrimSuffix(code, "h"))
		if err != nil || n < 1 || n > 10 {
			return periodOption{}, false
		}
		return periodOption{code, l.T("period.opt_hours", n), time.Duration(n) * time.Hour}, true
	case strings.HasSuffix(code, "d"):
		n, err := strconv.Atoi(strings.TrimSuffix(code, "d"))
		if err != nil || n < 1 || n > 14 {
			return periodOption{}, false
		}
		return periodOption{code, l.T("period.opt_days", n), time.Duration(n) * 24 * time.Hour}, true
	}
	return periodOption{}, false
}

func periodButtonRow(codes []string, label func(n int) string, suffix string, albumID string) []models.InlineKeyboardButton {
	row := make([]models.InlineKeyboardButton, 0, len(codes))
	for _, code := range codes {
		n, _ := strconv.Atoi(strings.TrimSuffix(code, suffix))
		row = append(row, models.InlineKeyboardButton{
			Text:         label(n),
			CallbackData: "set:pset:" + code + ":" + albumID,
		})
	}
	return row
}

func periodAlbumActive(user db.User, now time.Time) bool {
	return user.PeriodAlbumID != "" && user.PeriodAlbumUntil > now.Unix()
}

func periodAlbumLine(l *i18n.Locale, user db.User, now time.Time) string {
	if !periodAlbumActive(user, now) {
		return ""
	}
	until := time.Unix(user.PeriodAlbumUntil, 0)
	return l.T("period.line", esc(user.PeriodAlbumName), until.In(time.Local).Format("02.01 15:04"),
		humanAge(l, until.Sub(now)))
}

func periodAlbumKeyboard(l *i18n.Locale, user db.User, now time.Time) *models.InlineKeyboardMarkup {
	rows := [][]models.InlineKeyboardButton{
		{{Text: l.T("period.btn_new"), CallbackData: "set:pnew"}},
		{{Text: l.T("period.btn_pick_existing"), CallbackData: "set:ppick"}},
	}
	if periodAlbumActive(user, now) {
		rows = append(rows,
			[]models.InlineKeyboardButton{{Text: l.T("period.btn_change_duration"), CallbackData: "set:pdur"}},
			[]models.InlineKeyboardButton{{Text: l.T("period.btn_off"), CallbackData: "set:poff"}},
		)
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: l.T("period.btn_back"), CallbackData: "set:back"}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func periodDurationKeyboard(l *i18n.Locale, albumID string) *models.InlineKeyboardMarkup {
	hours := []string{"1h", "2h", "3h", "4h", "5h", "6h", "7h", "8h", "9h", "10h"}
	days := []string{"1d", "2d", "3d", "4d", "5d", "6d", "7d", "8d", "9d", "10d", "11d", "12d", "13d", "14d"}
	hourLabel := func(n int) string { return l.T("period.btn_hours", n) }
	dayLabel := func(n int) string { return l.T("period.btn_days", n) }

	rows := [][]models.InlineKeyboardButton{
		periodButtonRow(hours[:5], hourLabel, "h", albumID),
		periodButtonRow(hours[5:], hourLabel, "h", albumID),
		periodButtonRow(days[:7], dayLabel, "d", albumID),
		periodButtonRow(days[7:], dayLabel, "d", albumID),
		{{Text: l.T("period.btn_month"), CallbackData: "set:pset:1mo:" + albumID}},
		{{Text: l.T("period.btn_custom"), CallbackData: "set:pcustom:" + albumID}},
		{{Text: l.T("period.btn_back"), CallbackData: "set:period"}},
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) handlePeriodCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) bool {
	l := t.loc(user)
	now := time.Now()
	switch {
	case action == "period":
		menuLine := ""
		if periodAlbumActive(user, now) {
			until := time.Unix(user.PeriodAlbumUntil, 0)
			menuLine = l.T("period.menu_line", esc(user.PeriodAlbumName),
				until.In(time.Local).Format("02.01 15:04"), humanAge(l, until.Sub(now)))
		}
		text := strings.TrimRight(l.T("period.menu", menuLine), "\n")
		t.editMessage(ctx, cq, text, periodAlbumKeyboard(l, user, now))

	case action == "pnew":
		t.clearPending(ctx, user.TgID)
		prompt := t.sendMarkup(ctx, t.chatIDOf(cq), l.T("period.ask_name"),
			cancelKeyboard(l, "set:back"))
		pending := db.PendingInput{
			TgID: user.TgID, Kind: db.PendingPeriodName,
			ExpiresAt: now.Add(db.PendingInputTTL).Unix(),
		}
		if prompt != nil {
			id := int64(prompt.ID)
			pending.PromptMessageID = &id
		}
		if err := t.db.SetPendingInput(ctx, pending); err != nil {
			t.logger.Error("set pending input failed", "tg_id", user.TgID, "err", err)
		}

	case action == "pdur":
		t.editMessage(ctx, cq, l.T("period.ask_keep_duration", esc(user.PeriodAlbumName)),
			periodDurationKeyboard(l, user.PeriodAlbumID))

	case action == "poff":
		if err := t.db.SetPeriodAlbum(ctx, user.TgID, "", "", 0); err != nil {
			t.logger.Warn("disable period album failed", "err", err)
		}
		user.PeriodAlbumID, user.PeriodAlbumUntil = "", 0
		t.editMessage(ctx, cq, l.T("period.turned_off")+t.settingsText(user),
			t.settingsKeyboard(user))

	case strings.HasPrefix(action, "ppick"):
		page, _ := strconv.Atoi(strings.TrimPrefix(strings.TrimPrefix(action, "ppick"), ":"))
		t.askPeriodAlbum(ctx, cq, user, page)

	case strings.HasPrefix(action, "pick:"):
		albumID := strings.TrimPrefix(action, "pick:")
		t.editMessage(ctx, cq, l.T("period.ask_duration"), periodDurationKeyboard(l, albumID))

	case strings.HasPrefix(action, "pset:"):
		parts := strings.SplitN(strings.TrimPrefix(action, "pset:"), ":", 2)
		option, ok := periodByCode(l, parts[0])
		if !ok || len(parts) != 2 || parts[1] == "" {
			return true
		}
		t.enablePeriodAlbum(ctx, cq, user, parts[1], option)

	case strings.HasPrefix(action, "pcustom:"):
		t.askPeriodDuration(ctx, cq, user, strings.TrimPrefix(action, "pcustom:"))

	default:
		return false
	}
	return true
}

func (t *Bot) askPeriodAlbum(ctx context.Context, cq *models.CallbackQuery, user db.User, page int) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("period.connect_immich"), nil)
		return
	}
	albums, err := t.immich.WithKey(apiKey).ListAlbums(ctx)
	if err != nil {
		t.logger.Warn("list albums failed", "err", err)
		t.editMessage(ctx, cq, l.T("period.albums_list_failed"), nil)
		return
	}

	perPage := max(1, t.cfg.AlbumPageSize)
	pages := max(1, (len(albums)+perPage-1)/perPage)
	page = min(max(page, 0), pages-1)
	end := min(len(albums), (page+1)*perPage)

	rows := [][]models.InlineKeyboardButton{}
	for _, album := range albums[page*perPage : end] {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         truncateRunes(album.AlbumName, 28),
			CallbackData: "set:pick:" + album.ID,
		}})
	}
	if pages > 1 {
		nav := []models.InlineKeyboardButton{}
		if page > 0 {
			nav = append(nav, models.InlineKeyboardButton{Text: "⬅️", CallbackData: fmt.Sprintf("set:ppick:%d", page-1)})
		}
		nav = append(nav, models.InlineKeyboardButton{Text: fmt.Sprintf("%d/%d", page+1, pages), CallbackData: fmt.Sprintf("set:ppick:%d", page)})
		if page < pages-1 {
			nav = append(nav, models.InlineKeyboardButton{Text: "➡️", CallbackData: fmt.Sprintf("set:ppick:%d", page+1)})
		}
		rows = append(rows, nav)
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: l.T("period.btn_back"), CallbackData: "set:period"}})
	t.editMessage(ctx, cq, l.T("period.pick_album"), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (t *Bot) enablePeriodAlbum(ctx context.Context, cq *models.CallbackQuery, user db.User, albumID string, option periodOption) {
	l := t.loc(user)
	name := user.PeriodAlbumName
	if albumID != user.PeriodAlbumID || name == "" {
		name = t.albumNameByID(ctx, user, albumID)
	}
	until := time.Now().Add(option.Dur).Unix()
	if err := t.db.SetPeriodAlbum(ctx, user.TgID, albumID, name, until); err != nil {
		t.logger.Error("set period album failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("period.save_failed"), nil)
		return
	}
	user.PeriodAlbumID, user.PeriodAlbumName, user.PeriodAlbumUntil = albumID, name, until
	t.editMessage(ctx, cq, l.T("period.enabled")+t.settingsText(user),
		t.settingsKeyboard(user))
}

func (t *Bot) albumNameByID(ctx context.Context, user db.User, albumID string) string {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return l.T("period.album_default_name")
	}
	if albums, err := t.immich.WithKey(apiKey).ListAlbums(ctx); err == nil {
		for _, a := range albums {
			if a.ID == albumID {
				return a.AlbumName
			}
		}
	}
	return l.T("period.album_default_name")
}

func (t *Bot) createPeriodAlbumFromInput(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	name := strings.TrimSpace(msg.Text)
	if name == "" {
		t.sendText(ctx, msg.Chat.ID, l.T("period.empty_name"))
		return
	}
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendText(ctx, msg.Chat.ID, l.T("period.connect_immich"))
		return
	}
	album, err := t.immich.WithKey(apiKey).CreateAlbum(ctx, name, "", nil)
	if err != nil {
		t.logger.Warn("create period album failed", "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("period.album_create_failed"))
		return
	}
	t.clearPending(ctx, user.TgID)
	albumName := album.AlbumName
	if albumName == "" {
		albumName = name
	}
	if err := t.db.SetPeriodAlbum(ctx, user.TgID, album.ID, albumName, 0); err != nil {
		t.logger.Warn("save period album failed", "err", err)
	}
	t.sendMarkup(ctx, msg.Chat.ID, l.T("period.album_created", esc(albumName)),
		periodDurationKeyboard(l, album.ID))
}

func (t *Bot) askPeriodDuration(ctx context.Context, cq *models.CallbackQuery, user db.User, albumID string) {
	l := t.loc(user)
	if albumID == "" {
		return
	}
	name := user.PeriodAlbumName
	if albumID != user.PeriodAlbumID || name == "" {
		name = t.albumNameByID(ctx, user, albumID)
	}
	if err := t.db.SetPeriodAlbum(ctx, user.TgID, albumID, name, user.PeriodAlbumUntil); err != nil {
		t.logger.Warn("save period album failed", "err", err)
	}

	t.clearPending(ctx, user.TgID)
	prompt := t.sendMarkup(ctx, t.chatIDOf(cq),
		l.T("period.ask_custom_duration", esc(name)),
		cancelKeyboard(l, "set:back"))
	pending := db.PendingInput{
		TgID: user.TgID, Kind: db.PendingPeriodDur,
		ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix(),
	}
	if prompt != nil {
		id := int64(prompt.ID)
		pending.PromptMessageID = &id
	}
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set pending input failed", "tg_id", user.TgID, "err", err)
	}
}

func (t *Bot) applyPeriodDurationInput(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	dur, ok := parseDuration(msg.Text)
	if !ok {
		t.sendMarkup(ctx, msg.Chat.ID,
			l.T("period.bad_duration"),
			cancelKeyboard(l, "set:back"))
		return
	}
	if user.PeriodAlbumID == "" {
		t.clearPending(ctx, user.TgID)
		t.sendText(ctx, msg.Chat.ID, l.T("period.pick_album_first"))
		return
	}
	until := time.Now().Add(dur).Unix()
	if err := t.db.SetPeriodAlbum(ctx, user.TgID, user.PeriodAlbumID, user.PeriodAlbumName, until); err != nil {
		t.logger.Error("set period album failed", "tg_id", user.TgID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("period.save_failed"))
		return
	}
	t.clearPending(ctx, user.TgID)
	user.PeriodAlbumUntil = until
	t.sendMarkup(ctx, msg.Chat.ID, l.T("period.enabled")+
		t.settingsText(user), t.settingsKeyboard(user))
}

var durationRe = regexp.MustCompile(`(\d+)\s*(мин\p{L}*|мес\p{L}*|min\p{L}*|mo\p{L}*|ч\p{L}*|д\p{L}*|н\p{L}*|h\p{L}*|d\p{L}*|w\p{L}*)`)

func parseDuration(text string) (time.Duration, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	matches := durationRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return 0, false
	}
	var total time.Duration
	for _, m := range matches {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 100000 {
			return 0, false
		}
		var unit time.Duration
		switch u := m[2]; {
		case strings.HasPrefix(u, "мин"), strings.HasPrefix(u, "min"):
			unit = time.Minute
		case strings.HasPrefix(u, "мес"), strings.HasPrefix(u, "mo"):
			unit = 30 * 24 * time.Hour
		case strings.HasPrefix(u, "ч"), strings.HasPrefix(u, "h"):
			unit = time.Hour
		case strings.HasPrefix(u, "д"), strings.HasPrefix(u, "d"):
			unit = 24 * time.Hour
		case strings.HasPrefix(u, "н"), strings.HasPrefix(u, "w"):
			unit = 7 * 24 * time.Hour
		default:
			return 0, false
		}
		total += time.Duration(n) * unit
	}
	if total < 10*time.Minute || total > 365*24*time.Hour {
		return 0, false
	}
	return total, true
}

func humanLeft(l *i18n.Locale, d time.Duration) string {
	if d < time.Minute {
		return l.T("period.left_lt_minute")
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return l.T("period.left_d_h", days, hours)
	case hours > 0:
		return l.T("period.left_h_min", hours, mins)
	default:
		return l.T("period.left_min", mins)
	}
}
