package telegram

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

var (
	photoWindowOptions = []int{30, 45, 60, 90, 120, 180, 240, 300, 360}
	photoRadiusOptions = []int{500, 1000, 2000, 5000, 10000}
)

func (t *Bot) photoWindow(user db.User) int {
	if user.ImmichGeoWindowMinutes > 0 {
		return user.ImmichGeoWindowMinutes
	}
	return int(t.cfg.ImmichGeoWindow / time.Minute)
}

func (t *Bot) photoRadius(user db.User) int {
	if user.GeoClusterRadiusM > 0 {
		return user.GeoClusterRadiusM
	}
	return t.cfg.GeoClusterRadius
}

func radiusLabel(l *i18n.Locale, meters int) string {
	if meters < 1000 || meters%1000 != 0 {
		return l.T("texts.radius_m", meters)
	}
	return l.T("texts.radius_km", meters/1000)
}

func (t *Bot) photoGeoText(user db.User) string {
	l := t.loc(user)
	return l.T("cb.photo_geo_text",
		windowLabel(l, t.photoWindow(user)), radiusLabel(l, t.photoRadius(user)),
		windowLabel(l, int(t.cfg.ImmichGeoWindow/time.Minute)), radiusLabel(l, t.cfg.GeoClusterRadius))
}

func photoGeoKeyboard(l *i18n.Locale, window, radius int) *models.InlineKeyboardMarkup {
	mark := func(on bool, text string) string {
		if on {
			return "• " + text
		}
		return text
	}
	rows := optionRows(photoWindowOptions, 3, func(m int) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{
			Text:         mark(m == window, windowLabel(l, m)),
			CallbackData: fmt.Sprintf("set:photoset:w:%d", m),
		}
	})
	rows = append(rows, optionRows(photoRadiusOptions, 3, func(m int) models.InlineKeyboardButton {
		return models.InlineKeyboardButton{
			Text:         mark(m == radius, radiusLabel(l, m)),
			CallbackData: fmt.Sprintf("set:photoset:r:%d", m),
		}
	})...)
	rows = append(rows, []models.InlineKeyboardButton{{Text: l.T("cb.btn_back"), CallbackData: "set:back"}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) setPhotoGeo(ctx context.Context, cq *models.CallbackQuery, user db.User, raw string) {
	l := t.loc(user)
	kind, val, ok := strings.Cut(raw, ":")
	n, err := strconv.Atoi(val)
	if !ok || err != nil {
		return
	}

	switch {
	case kind == "w" && slices.Contains(photoWindowOptions, n):
		err = t.db.SetImmichGeoWindowMinutes(ctx, user.TgID, n)
		user.ImmichGeoWindowMinutes = n
	case kind == "r" && slices.Contains(photoRadiusOptions, n):
		err = t.db.SetGeoClusterRadius(ctx, user.TgID, n)
		user.GeoClusterRadiusM = n
	default:
		return
	}
	if err != nil {
		t.logger.Error("set photo geo failed", "tg_id", user.TgID, "err", err)
		t.editMessage(ctx, cq, l.T("cb.save_failed"), nil)
		return
	}
	t.editMessage(ctx, cq, t.photoGeoText(user), photoGeoKeyboard(l, t.photoWindow(user), t.photoRadius(user)))
}
