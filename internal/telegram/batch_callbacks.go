package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/archives"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func (t *Bot) handleBatchCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, rest string, answer *string) {
	l := t.loc(user)
	batchID, action, ok := parseBatchRef(rest)
	if !ok {
		return
	}

	batch, found, err := t.db.BatchByID(ctx, batchID)
	if err != nil || !found {
		return
	}
	if batch.TgID != user.TgID {
		return
	}

	switch {
	case action == "date":
		t.askDate(ctx, l, batch)
	case action == "datetext":
		t.askDateText(ctx, l, batch)
	case strings.HasPrefix(action, "dt:"):
		t.pickHour(ctx, l, cq, batch, strings.TrimPrefix(action, "dt:"))
	case strings.HasPrefix(action, "dh:"):
		t.handleHourChoice(ctx, l, cq, batch, strings.TrimPrefix(action, "dh:"))
	case strings.HasPrefix(action, "dm:"):
		t.handleMinuteChoice(ctx, cq, user, batch, strings.TrimPrefix(action, "dm:"))
	case strings.HasPrefix(action, "geop:"):
		t.applyGeoOption(ctx, cq, user, batch, strings.TrimPrefix(action, "geop:"))
	case action == "geo":
		t.askGeo(ctx, l, batch)
	case action == "caption":
		t.applySuggestedCaption(ctx, cq, user, batch)
	case action == "desc":
		t.askDescription(ctx, batch, user)
	case action == "desclast":
		t.applyLastDescription(ctx, cq, user, batch)
	case action == "descclear":
		t.clearDescription(ctx, cq, user, batch)
	case action == "retry":
		t.retryFailed(ctx, cq, user, batch)
	case action == "album":
		t.askAlbum(ctx, cq, user, batch, 0)
	case action == "albumlast":
		t.applyLastAlbum(ctx, cq, user, batch, answer)
	case action == "delete":
		t.askDelete(ctx, l, cq, batch)
	case action == "delyes":
		t.deleteBatch(ctx, cq, user, batch)
	case action == "delno", action == "cancel":
		t.clearPendingAndEdit(ctx, cq, user, batch)
	case action == "regeo":
		t.startRegeo(user, batch, answer)
	case strings.HasPrefix(action, "rg:"):
		t.pickRegeo(ctx, user, batch, strings.TrimPrefix(action, "rg:"))
	case strings.HasPrefix(action, "repl:"):
		t.answerReplace(ctx, cq, l, batch, strings.TrimPrefix(action, "repl:"), true, answer)
	case strings.HasPrefix(action, "repn:"):
		t.answerReplace(ctx, cq, l, batch, strings.TrimPrefix(action, "repn:"), false, answer)
	case action == "restore":
		t.restoreBatch(ctx, cq, user, batch)
	}
}

func parseBatchRef(rest string) (batchID int64, action string, ok bool) {
	idPart, action, found := strings.Cut(rest, ":")
	if !found || action == "" {
		return 0, "", false
	}
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, action, true
}

func (t *Bot) askDate(ctx context.Context, l *i18n.Locale, batch db.Batch) {
	t.clearPending(ctx, batch.TgID)
	t.askDateNow(ctx, l, batch)
}

func (t *Bot) askDateText(ctx context.Context, l *i18n.Locale, batch db.Batch) {
	t.editCardMessage(ctx, batch, l.T("bcb.ask_date_text", esc(batch.Timezone)), cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
	t.setPending(ctx, batch.TgID, db.PendingDate, batch.BatchID)
}

func (t *Bot) handleHourChoice(ctx context.Context, l *i18n.Locale, cq *models.CallbackQuery, batch db.Batch, rest string) {
	date, hourPart, ok := strings.Cut(rest, ":")
	if !ok {
		return
	}
	hour, err := strconv.Atoi(hourPart)
	if err != nil || hour < 0 || hour > 23 {
		return
	}
	t.pickMinute(ctx, l, cq, batch, date, hour)
}

func (t *Bot) handleMinuteChoice(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, rest string) {
	parts := strings.Split(rest, ":")
	if len(parts) != 3 {
		return
	}
	hour, errHour := strconv.Atoi(parts[1])
	minute, errMinute := strconv.Atoi(parts[2])
	if errHour != nil || errMinute != nil {
		return
	}
	t.applyDateChoice(ctx, cq, user, batch, parts[0], hour, minute)
}

func (t *Bot) askGeo(ctx context.Context, l *i18n.Locale, batch db.Batch) {
	t.editCardMessage(ctx, batch,
		l.T("bcb.ask_geo"),
		cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
	t.setPending(ctx, batch.TgID, db.PendingGeoText, batch.BatchID)
}

func (t *Bot) askDescription(ctx context.Context, batch db.Batch, user db.User) {
	l := t.loc(user)
	var b strings.Builder
	b.WriteString(l.T("bcb.desc_title"))

	current := strings.TrimSpace(derefString(batch.AppliedDescription))
	if current != "" {
		b.WriteString(l.T("bcb.desc_current", esc(truncateRunes(current, 200))))
	}

	lastActive := lastCaptionActive(user, batch, time.Now())
	if lastActive {
		b.WriteString(l.T("bcb.desc_recent", esc(truncateRunes(user.LastCaption, 200))))
	}

	b.WriteString(l.T("bcb.desc_prompt"))

	rows := make([][]models.InlineKeyboardButton, 0, 3)
	if lastActive {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         l.T("bcb.btn_desc_apply_last"),
			CallbackData: fmt.Sprintf("b:%d:desclast", batch.BatchID),
		}})
	}
	if current != "" {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         l.T("bcb.btn_desc_clear"),
			CallbackData: fmt.Sprintf("b:%d:descclear", batch.BatchID),
		}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{
		Text:         l.T("bcb.btn_cancel"),
		CallbackData: fmt.Sprintf("b:%d:cancel", batch.BatchID),
	}})

	t.editCardMessage(ctx, batch, b.String(), &models.InlineKeyboardMarkup{InlineKeyboard: rows})
	t.setPending(ctx, batch.TgID, db.PendingDesc, batch.BatchID)
}

func (t *Bot) applyLastDescription(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	if !lastCaptionActive(user, batch, time.Now()) {
		t.editMessage(ctx, cq, l.T("bcb.button_stale_desc"), nil)
		t.editCard(ctx, batch)
		return
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	if err := t.saveDescription(ctx, user, batch, apiKey, user.LastCaption); err != nil {
		t.logger.Warn("apply last caption failed", "batch_id", batch.BatchID, "err", err)
		t.editMessage(ctx, cq, l.T("bcb.desc_rejected"), nil)
		return
	}

	t.clearPending(ctx, user.TgID)
	if fresh, found, err := t.db.BatchByID(ctx, batch.BatchID); err == nil && found {
		batch = fresh
	}
	t.editCard(ctx, batch)
}

func (t *Bot) showCardNotice(ctx context.Context, l *i18n.Locale, batch db.Batch, text string) {
	t.editCardMessage(ctx, batch, text, cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
}

func (t *Bot) setPending(ctx context.Context, tgID int64, kind string, batchID int64) {
	pending := db.PendingInput{
		TgID:      tgID,
		Kind:      kind,
		BatchID:   &batchID,
		ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix(),
	}
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set pending input failed", "tg_id", tgID, "err", err)
	}
}

func (t *Bot) applySuggestedCaption(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	if batch.SuggestedCaption == nil {
		return
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	ids, err := t.db.AssetIDs(ctx, batch.BatchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batch.BatchID, "err", err)
	}

	caption := *batch.SuggestedCaption
	if len(ids) > 0 {
		if err := t.immich.WithKey(apiKey).UpdateAssets(ctx, immich.AssetPatch{
			IDs:         ids,
			Description: &caption,
		}); err != nil {
			t.logger.Warn("apply caption failed", "batch_id", batch.BatchID, "err", err)
			t.editMessage(ctx, cq, l.T("bcb.desc_rejected"), nil)
			return
		}
	}
	if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.AppliedDescription = &caption
		return true
	}); ok {
		batch = fresh
	}
	if err := t.db.SetLastCaption(ctx, user.TgID, caption, time.Now().Unix()); err != nil {
		t.logger.Warn("save last caption failed", "tg_id", user.TgID, "err", err)
	}
	t.editCard(ctx, batch)
}

func (t *Bot) clearDescription(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	ids, err := t.db.AssetIDs(ctx, batch.BatchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batch.BatchID, "err", err)
	}
	if len(ids) > 0 {
		empty := ""
		if err := t.immich.WithKey(apiKey).UpdateAssets(ctx, immich.AssetPatch{
			IDs:         ids,
			Description: &empty,
		}); err != nil {
			t.logger.Warn("clear description failed", "batch_id", batch.BatchID, "err", err)
			t.editMessage(ctx, cq, l.T("bcb.desc_clear_failed"), nil)
			return
		}
	}

	if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.AppliedDescription = nil
		return true
	}); ok {
		batch = fresh
	}
	t.editCard(ctx, batch)
}

func (t *Bot) askDelete(ctx context.Context, l *i18n.Locale, cq *models.CallbackQuery, batch db.Batch) {
	t.editMessage(ctx, cq, l.T("bcb.delete_ask", batch.PhotosCount+batch.VideosCount),
		&models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: l.T("bcb.btn_delete_yes"), CallbackData: fmt.Sprintf("b:%d:delyes", batch.BatchID)},
				{Text: l.T("bcb.btn_cancel"), CallbackData: fmt.Sprintf("b:%d:delno", batch.BatchID)},
			},
		}})
}

func (t *Bot) deleteBatch(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	t.dropReplaces(batch.BatchID)
	t.cancelGeoSearch(batch.BatchID)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	// mark first: an upload finishing after this sees the status and trashes its own asset
	prev := batch.Status
	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		if b.Status == db.BatchDeleted {
			return false
		}
		prev = b.Status
		b.Status = db.BatchDeleted
		return true
	})
	if !ok {
		t.editMessage(ctx, cq, l.T("bcb.delete_failed"), nil)
		return
	}
	batch = fresh

	ids, err := t.db.AssetIDs(ctx, batch.BatchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batch.BatchID, "err", err)
	}

	if len(ids) > 0 {
		if err := t.immich.WithKey(apiKey).DeleteAssets(ctx, ids, false); err != nil {
			t.logger.Warn("delete assets failed", "batch_id", batch.BatchID, "err", err)
			t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
				b.Status = prev
				return true
			})
			t.editMessage(ctx, cq, l.T("bcb.delete_failed"), nil)
			return
		}
	}

	if batch.MapMessageID != nil {
		if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
			ChatID:    batch.ChatID,
			MessageID: int(*batch.MapMessageID),
		}); err != nil {
			t.logger.Debug("delete map failed", "err", err)
		}
		if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
			b.MapMessageID = nil
			return true
		}); ok {
			batch = fresh
		}
	}

	t.editCard(ctx, batch)
}

func (t *Bot) restoreBatch(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	ids, err := t.db.AssetIDs(ctx, batch.BatchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batch.BatchID, "err", err)
	}
	if err := t.immich.WithKey(apiKey).RestoreAssets(ctx, ids); err != nil {
		t.logger.Warn("restore assets failed", "batch_id", batch.BatchID, "err", err)
		t.editMessage(ctx, cq, l.T("bcb.restore_failed"), nil)
		return
	}

	if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		if b.Status != db.BatchDeleted {
			return false
		}
		b.Status = db.BatchCompleted
		return true
	}); ok {
		batch = fresh
	}
	t.editCard(ctx, batch)
}

func (t *Bot) applyLastAlbum(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, answer *string) {
	l := t.loc(user)
	if !lastAlbumActive(user, batch, time.Now()) {
		*answer = l.T("bcb.button_stale_album")
		t.editCard(ctx, batch)
		return
	}
	t.applyAlbum(ctx, cq, user, batch, user.LastAlbumID)
}

func (t *Bot) clearPendingAndEdit(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	t.cancelGeoSearch(batch.BatchID)
	t.clearPending(ctx, user.TgID)
	t.editCard(ctx, batch)
}

func (t *Bot) retryFailed(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("bcb.connect_immich"), nil)
		return
	}

	t.spawn(func(ctx context.Context) { t.runRetry(ctx, l, batch.BatchID, apiKey) })
}

func (t *Bot) runRetry(ctx context.Context, l *i18n.Locale, batchID int64, apiKey string) {
	unlock := t.lockBatch(batchID)
	defer unlock()

	batch, ok, err := t.db.BatchByID(ctx, batchID)
	if err != nil || !ok || batch.Status == db.BatchDeleted {
		return
	}

	// read under the lock, a second tap finds nothing left to retry
	assets, err := t.db.FailedAssets(ctx, batchID)
	if err != nil {
		t.logger.Warn("list failed assets failed", "batch_id", batchID, "err", err)
		return
	}

	timeout := uploadTimeout
	for _, a := range assets {
		if a.Kind == kindArchive {
			timeout = archiveTimeout
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for _, a := range assets {
		item := mediaItem{
			FileID:       a.FileID,
			FileUniqueID: a.FileUniqueID,
			Kind:         a.Kind,
			FileName:     a.FileName,
			MIME:         a.MIME,
		}
		if a.Kind != kindArchive {
			t.uploadMedia(ctx, l, nil, &batch, item, apiKey, false)
			continue
		}
		// sending the zip itself to immich would just fail, unpack it again
		format, ok := archives.Detect(a.FileName, a.MIME)
		if !ok {
			continue
		}
		item.IsArchive = true
		item.ArchiveFormat = format
		t.uploadArchive(ctx, l, nil, &batch, item, apiKey, false)
		t.finishFile(ctx, l, &batch)
	}
}

func (t *Bot) clearPending(ctx context.Context, tgID int64) {
	if err := t.db.ClearPendingInput(ctx, tgID); err != nil {
		t.logger.Warn("clear pending failed", "err", err)
	}
}
