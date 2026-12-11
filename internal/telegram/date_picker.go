package telegram

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func (t *Bot) applyDate(ctx context.Context, user db.User, batch db.Batch, parsed time.Time, force bool) error {
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return err
	}
	client := t.immich.WithKey(apiKey)

	set := t.manualSet(ctx, client, batch.BatchID, fieldDate, true)
	if !force && t.askReplace(ctx, t.loc(user), batch, fieldDate, set, func(ctx context.Context) {
		if err := t.applyDate(ctx, user, batch, parsed, true); err == nil {
			t.redrawCard(ctx, batch.BatchID)
			t.autoRegeo(user, batch.BatchID)
		}
	}) {
		return errReplaceAsked
	}

	t.writeSet(ctx, client, batch.BatchID, set, force, immich.AssetPatch{DateTimeOriginal: &parsed})

	t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.TargetTimestamp = parsed.Unix()
		b.ManualDateOverride = true
		b.NaiveExifLocal = nil
		b.DateSource = "manual"
		return true
	})
	return nil
}

func quickDateKeyboard(l *i18n.Locale, batch db.Batch) *models.InlineKeyboardMarkup {
	loc := batchLoc(batch)
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	prefix := fmt.Sprintf("b:%d:dt:", batch.BatchID)

	dayButton := func(offset int, name string) models.InlineKeyboardButton {
		d := today.AddDate(0, 0, -offset)
		label := d.Format("02.01.2006")
		if name != "" {
			label = name + " " + d.Format("02.01")
		}
		return models.InlineKeyboardButton{Text: label, CallbackData: prefix + d.Format("2006-01-02")}
	}

	rows := [][]models.InlineKeyboardButton{
		{dayButton(0, l.T("datepicker.today")), dayButton(1, l.T("datepicker.yesterday"))},
		{dayButton(2, l.T("datepicker.day_before"))},
		{dayButton(3, ""), dayButton(4, ""), dayButton(5, "")},
		{dayButton(6, ""), dayButton(7, "")},
		{{Text: l.T("datepicker.btn_manual"), CallbackData: fmt.Sprintf("b:%d:datetext", batch.BatchID)}},
		{{Text: l.T("datepicker.btn_cancel"), CallbackData: fmt.Sprintf("b:%d:cancel", batch.BatchID)}},
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func hourKeyboard(l *i18n.Locale, batchID int64, date string) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, 5)
	row := make([]models.InlineKeyboardButton, 0, 6)
	for h := 0; h < 24; h++ {
		row = append(row, models.InlineKeyboardButton{
			Text:         fmt.Sprintf("%02d", h),
			CallbackData: fmt.Sprintf("b:%d:dh:%s:%02d", batchID, date, h),
		})
		if len(row) == 6 {
			rows = append(rows, row)
			row = []models.InlineKeyboardButton{}
		}
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{{Text: l.T("datepicker.btn_back"), CallbackData: fmt.Sprintf("b:%d:date", batchID)}},
		[]models.InlineKeyboardButton{{Text: l.T("datepicker.btn_cancel"), CallbackData: fmt.Sprintf("b:%d:cancel", batchID)}},
	)
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func minuteKeyboard(l *i18n.Locale, batchID int64, date string, hour int) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, 4)
	row := make([]models.InlineKeyboardButton, 0, 6)
	for m := 0; m < 60; m += 5 {
		row = append(row, models.InlineKeyboardButton{
			Text:         fmt.Sprintf("%02d", m),
			CallbackData: fmt.Sprintf("b:%d:dm:%s:%02d:%02d", batchID, date, hour, m),
		})
		if len(row) == 6 {
			rows = append(rows, row)
			row = []models.InlineKeyboardButton{}
		}
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{{Text: l.T("datepicker.btn_back"), CallbackData: fmt.Sprintf("b:%d:dt:%s", batchID, date)}},
		[]models.InlineKeyboardButton{{Text: l.T("datepicker.btn_cancel"), CallbackData: fmt.Sprintf("b:%d:cancel", batchID)}},
	)
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) askDateNow(ctx context.Context, l *i18n.Locale, batch db.Batch) {
	t.editCardMessage(ctx, batch,
		l.T("datepicker.pick_date", esc(batch.Timezone)),
		quickDateKeyboard(l, batch))
}

func (t *Bot) pickHour(ctx context.Context, l *i18n.Locale, cq *models.CallbackQuery, batch db.Batch, date string) {
	t.editMessage(ctx, cq,
		l.T("datepicker.pick_hour", humanDate(l, date, batchLoc(batch))),
		hourKeyboard(l, batch.BatchID, date))
}

func (t *Bot) pickMinute(ctx context.Context, l *i18n.Locale, cq *models.CallbackQuery, batch db.Batch, date string, hour int) {
	t.editMessage(ctx, cq,
		l.T("datepicker.pick_minute", humanDate(l, date, batchLoc(batch)), hour),
		minuteKeyboard(l, batch.BatchID, date, hour))
}

func (t *Bot) applyDateChoice(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, date string, hour, minute int) {
	l := t.loc(user)
	loc := batchLoc(batch)
	parsed, err := time.ParseInLocation("2006-01-02 15:04", fmt.Sprintf("%s %02d:%02d", date, hour, minute), loc)
	if err != nil {
		t.editMessage(ctx, cq, l.T("datepicker.bad_date"), nil)
		return
	}

	err = t.applyDate(ctx, user, batch, parsed, false)
	if err != nil && !errors.Is(err, errReplaceAsked) {
		t.editMessage(ctx, cq, l.T("datepicker.connect_immich"), nil)
		return
	}
	t.clearPending(ctx, user.TgID)
	if fresh, found, err := t.db.BatchByID(ctx, batch.BatchID); err == nil && found {
		batch = fresh
	}
	t.editCard(ctx, batch)
	if err == nil {
		t.autoRegeo(user, batch.BatchID)
	}
}

func humanDate(l *i18n.Locale, date string, loc *time.Location) string {
	if parsed, err := time.ParseInLocation("2006-01-02", date, loc); err == nil {
		return parsed.Format("02.01.2006") + ", " + weekdayShort(l, parsed.Weekday())
	}
	return date
}

func weekdayShort(l *i18n.Locale, d time.Weekday) string {
	return [...]string{l.T("datepicker.wd_sun"), l.T("datepicker.wd_mon"), l.T("datepicker.wd_tue"), l.T("datepicker.wd_wed"), l.T("datepicker.wd_thu"), l.T("datepicker.wd_fri"), l.T("datepicker.wd_sat")}[d]
}
