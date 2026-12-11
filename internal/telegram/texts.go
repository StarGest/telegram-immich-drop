package telegram

import (
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

func helpTextFor(l *i18n.Locale, username string, admin, debug bool) string {
	text := l.T("texts.help", "@"+username)
	if debug {
		text += l.T("texts.help_debug")
	}
	if admin {
		text += l.T("texts.help_admin")
	}
	return text + l.T("texts.help_close")
}

func rotateConfirmText(l *i18n.Locale) string { return l.T("texts.rotate_confirm") }

// immich groups its rights by resource, the same order keeps the list easy to scan
var permissionGroups = []struct {
	title string
	prefixes []string
}{
	{"asset", []string{"asset."}},
	{"album", []string{"album."}},
	{"albumAsset", []string{"albumAsset.", "albumUser."}},
	{"face", []string{"face."}},
	{"map", []string{"map."}},
	{"notification", []string{"notification."}},
	{"person", []string{"person."}},
	{"user", []string{"user."}},
	{"sharedLink", []string{"sharedLink."}},
}

// every right the bot calls, immich rejects the request without it
func permissionList() string {
	var b strings.Builder
	b.WriteString("<blockquote expandable>")
	first := true
	for _, g := range permissionGroups {
		var lines []string
		for _, p := range immich.RequiredPermissions {
			for _, prefix := range g.prefixes {
				if strings.HasPrefix(p, prefix) {
					lines = append(lines, "<code>"+p+"</code>")
					break
				}
			}
		}
		if len(lines) == 0 {
			continue
		}
		if !first {
			b.WriteString("\n\n")
		}
		first = false
		b.WriteString("<b>" + g.title + "</b>\n")
		b.WriteString(strings.Join(lines, "\n"))
	}
	b.WriteString("</blockquote>")
	return b.String()
}

func askAPIKeyText(l *i18n.Locale) string { return l.T("texts.ask_api_key", permissionList()) }

func invalidKeyText(l *i18n.Locale) string { return l.T("texts.invalid_key") }

func rotateConfirmKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("texts.btn_rotate_yes"), CallbackData: "set:rotate_yes"}},
		{{Text: l.T("texts.btn_back"), CallbackData: "set:back"}},
	}}
}

// empty or removed language falls back to BOT_LANG inside i18n.Get
func (t *Bot) loc(user db.User) *i18n.Locale {
	return i18n.Get(user.Lang)
}

func (t *Bot) settingsText(user db.User) string {
	l := t.loc(user)
	trackerURL := t.trackerURL(user.TrackerToken)
	var b strings.Builder
	b.WriteString(l.T("texts.settings_title"))

	if user.ImmichAPIKeyEnc == "" {
		b.WriteString(l.T("texts.immich_not_connected"))
	} else {
		name := user.ImmichUserName
		if name == "" {
			name = l.T("texts.immich_connected_name")
		}
		b.WriteString(l.T("texts.immich_user", esc(name)))
	}

	b.WriteString(l.T("texts.map_line", esc(maps.Label(l, user.MapProvider))))
	b.WriteString(periodAlbumLine(l, user, time.Now()))

	b.WriteString(l.T("texts.geo_sources", windowLabel(l, t.trackerWindow(user)), windowLabel(l, t.photoWindow(user)), t.geoWindow(user)))
	b.WriteString(l.T("texts.tracker_link", esc(trackerURL)))
	b.WriteString(l.T("texts.tracker_hint"))
	return b.String()
}

// 0 in the db means the user never picked a value, then the env default applies
func trackerWindowOf(user db.User, def time.Duration) int {
	if user.TrackerWindowMinutes > 0 {
		return user.TrackerWindowMinutes
	}
	return int(def / time.Minute)
}

func (t *Bot) trackerWindow(user db.User) int {
	return trackerWindowOf(user, t.cfg.TrackerMatchWindow)
}

func (t *Bot) geoWindow(user db.User) int {
	return geoWindowOf(user, t.cfg.BatchGeoFallbackWindow)
}

func windowLabel(l *i18n.Locale, minutes int) string {
	if minutes < 60 {
		return l.T("texts.window_min", minutes)
	}
	h, m := minutes/60, minutes%60
	if m == 0 {
		return l.T("texts.window_h", h)
	}
	return l.T("texts.window_h_min", h, m)
}

func geoWindowOf(user db.User, def time.Duration) int {
	if user.GeoWindowHours > 0 {
		return user.GeoWindowHours
	}
	return int(def / time.Hour)
}

func (t *Bot) settingsKeyboard(user db.User) *models.InlineKeyboardMarkup {
	l := t.loc(user)
	k := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("texts.btn_change_key"), CallbackData: "set:key"}},
		{
			{Text: l.T("texts.btn_guide_traccar"), CallbackData: "set:guide_traccar"},
			{Text: l.T("texts.btn_guide_owntracks"), CallbackData: "set:guide_owntracks"},
		},
		{{Text: l.T("texts.btn_guide_telegram"), CallbackData: "set:guide_telegram"}},
		{{Text: l.T("texts.btn_rotate"), CallbackData: "set:rotate"}},
		{{Text: l.T("texts.btn_search_limit", searchLimitOf(user)), CallbackData: "set:search"}},
		{{Text: l.T("texts.btn_tracker_window", windowLabel(l, t.trackerWindow(user))), CallbackData: "set:tracker"}},
		{{Text: l.T("texts.btn_photo_geo", windowLabel(l, t.photoWindow(user)), radiusLabel(l, t.photoRadius(user))), CallbackData: "set:photo"}},
		{{Text: l.T("texts.btn_geo_window", t.geoWindow(user)), CallbackData: "set:geo"}},
		{{Text: l.T("texts.btn_albums"), CallbackData: "am:list:0"}},
		{{Text: l.T("texts.btn_period_album"), CallbackData: "set:period"}},
		{{Text: l.T("texts.btn_map", maps.Label(l, user.MapProvider)), CallbackData: "set:map"}},
		{{Text: l.T("texts.btn_lang", l.Name), CallbackData: "set:lang"}},
	}}
	return withClose(l, k)
}

func backKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("cb.btn_back"), CallbackData: "set:back"}},
	}}
}

func closeRow(l *i18n.Locale) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{{Text: l.T("common.btn_close"), CallbackData: "x"}}
}

func withClose(l *i18n.Locale, k *models.InlineKeyboardMarkup) *models.InlineKeyboardMarkup {
	if k == nil {
		k = &models.InlineKeyboardMarkup{}
	}
	k.InlineKeyboard = append(k.InlineKeyboard, closeRow(l))
	return k
}

func closeKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{closeRow(l)}}
}

func cancelKeyboard(l *i18n.Locale, action string) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("texts.btn_cancel"), CallbackData: action}},
	}}
}

func accessDeniedText(l *i18n.Locale, tgID int64) string {
	return l.T("texts.access_denied", tgID)
}

func statusText(l *i18n.Locale, user db.User, last *db.Location, lastBatch *db.Batch, now time.Time) string {
	var b strings.Builder
	b.WriteString(l.T("texts.status_title"))

	if user.ImmichAPIKeyEnc == "" {
		b.WriteString(l.T("texts.immich_not_connected"))
	} else {
		b.WriteString(l.T("texts.immich_connected"))
	}

	b.WriteString(l.T("texts.status_tracker_token"))
	b.WriteString(periodAlbumLine(l, user, now))

	var details strings.Builder
	if lastBatch != nil {
		loc := batchLoc(*lastBatch)
		files := lastBatch.PhotosCount + lastBatch.VideosCount
		details.WriteString(l.T("texts.status_last_upload",
			time.Unix(lastBatch.TargetTimestamp, 0).In(loc).Format("02.01.2006 15:04"),
			files, l.Plural("texts.file_plural", files)))
	}

	if user.LastAlbumID != "" && now.Sub(time.Unix(user.LastAlbumAt, 0)) <= lastAlbumTTL {
		name := user.LastAlbumName
		if name == "" {
			name = l.T("texts.last_album_default")
		}
		left := lastAlbumTTL - now.Sub(time.Unix(user.LastAlbumAt, 0))
		details.WriteString(l.T("texts.status_recent_album", esc(name), humanAge(l, left)))
	}

	if last == nil {
		details.WriteString(l.T("texts.status_no_points"))
	} else {
		loc, err := time.LoadLocation(last.TzName)
		if err != nil {
			loc = time.UTC
		}
		when := time.Unix(last.Timestamp, 0).In(loc)
		age := now.Sub(time.Unix(last.Timestamp, 0))
		details.WriteString(l.T("texts.status_last_point",
			when.Format("02.01.2006 15:04"), esc(last.TzName), esc(last.Source), humanAge(l, age)))
	}

	b.WriteString("\n<blockquote>")
	b.WriteString(strings.Trim(details.String(), "\n"))
	b.WriteString("</blockquote>")
	return b.String()
}

func humanAge(l *i18n.Locale, d time.Duration) string {
	switch {
	case d < time.Minute:
		return l.T("texts.age_lt_minute")
	case d < time.Hour:
		return l.T("texts.age_min", int(d.Minutes()))
	case d < 24*time.Hour:
		return l.T("texts.age_h", int(d.Hours()))
	default:
		return l.T("texts.age_d", int(d.Hours()/24))
	}
}
