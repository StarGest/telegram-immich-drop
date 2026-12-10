package telegram

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const searchPageSize = 10

const defaultSearchLimit = 20

func searchLimitOf(user db.User) int {
	if user.SearchLimit > 0 {
		return user.SearchLimit
	}
	return defaultSearchLimit
}

func (t *Bot) beginSearch(parent context.Context, tgID int64) (context.Context, context.CancelFunc, uint64) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)

	t.searchMu.Lock()
	previous := t.searchCancel[tgID]
	t.searchToken[tgID]++
	token := t.searchToken[tgID]
	t.searchCancel[tgID] = cancel
	t.searchMu.Unlock()

	if previous != nil {
		previous()
	}
	return ctx, cancel, token
}

func (t *Bot) finishSearch(tgID int64, token uint64) {
	t.searchMu.Lock()
	if t.searchToken[tgID] == token {
		delete(t.searchCancel, tgID)
	}
	t.searchMu.Unlock()
}

func (t *Bot) cancelSearch(tgID int64) {
	t.searchMu.Lock()
	cancel := t.searchCancel[tgID]
	delete(t.searchCancel, tgID)
	t.searchMu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (t *Bot) handleSearchCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) {
	switch action {
	case "cancel":
		t.cancelSearch(user.TgID)
		t.deleteInputMessage(ctx, cq.Message.Message)
	case "pcancel":
		t.clearPending(ctx, user.TgID)
		t.deleteInputMessage(ctx, cq.Message.Message)
	}
}

func (t *Bot) handleSearch(ctx context.Context, msg *models.Message, user db.User, query string, status *models.Message) {
	l := t.loc(user)
	query = strings.TrimSpace(query)
	if query == "" {
		t.askSearchQuery(ctx, msg, user)
		return
	}
	t.clearPending(ctx, user.TgID)

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("search.connect_immich"))
		return
	}

	limit := searchLimitOf(user)

	statusText := l.T("search.searching", esc(truncateRunes(query, 80)))
	if status != nil {
		t.showSearchStatus(ctx, l, status, statusText)
	} else {
		status = t.sendSearchStatus(ctx, l, msg, statusText)
	}

	t.spawn(func(ctx context.Context) {
		t.runSearch(ctx, user, apiKey, query, limit, msg.Chat.ID, msg.MessageThreadID, status)
	})
}

func (t *Bot) askSearchQuery(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	sent := t.sendMarkup(ctx, msg.Chat.ID,
		l.T("search.ask"),
		cancelKeyboard(l, "s:pcancel"))

	pending := db.PendingInput{
		TgID:      user.TgID,
		Kind:      db.PendingSearch,
		ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix(),
	}
	if sent != nil {
		id := int64(sent.ID)
		pending.PromptMessageID = &id
	}
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set search pending failed", "tg_id", user.TgID, "err", err)
	}
}

func (t *Bot) applySearchInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) {
	query := strings.TrimSpace(msg.Text)
	if query == "" {
		t.askSearchQuery(ctx, msg, user)
		return
	}
	t.deleteInputMessage(ctx, msg)

	var status *models.Message
	if pending.PromptMessageID != nil {
		status = &models.Message{ID: int(*pending.PromptMessageID), Chat: models.Chat{ID: msg.Chat.ID}}
	}
	t.handleSearch(ctx, msg, user, query, status)
}

func (t *Bot) showSearchStatus(ctx context.Context, l *i18n.Locale, status *models.Message, text string) {
	_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:             status.Chat.ID,
		MessageID:          status.ID,
		Text:               text,
		ParseMode:          models.ParseModeHTML,
		ReplyMarkup:        cancelKeyboard(l, "s:cancel"),
		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "not modified") {
		t.logger.Debug("show search status failed", "err", err)
	}
}

func (t *Bot) sendSearchStatus(ctx context.Context, l *i18n.Locale, msg *models.Message, text string) *models.Message {
	params := &bot.SendMessageParams{
		ChatID:             msg.Chat.ID,
		Text:               text,
		ParseMode:          models.ParseModeHTML,
		ReplyMarkup:        cancelKeyboard(l, "s:cancel"),
		LinkPreviewOptions: noLinkPreview(),
	}
	if msg.IsTopicMessage {
		params.MessageThreadID = msg.MessageThreadID
	}

	sent, err := t.api.SendMessage(ctx, params)
	if err != nil {
		t.logger.Warn("send search status failed", "err", err)
		return nil
	}
	return sent
}

func (t *Bot) runSearch(ctx context.Context, user db.User, apiKey, query string, limit int,
	chatID any, threadID int, status *models.Message) {
	l := t.loc(user)
	searchCtx, cancel, token := t.beginSearch(ctx, user.TgID)
	defer cancel()
	defer t.finishSearch(user.TgID, token)

	stopSpinner := t.startSearchSpinner(ctx, status,
		l.T("search.spinner", esc(truncateRunes(query, 60))), cancelKeyboard(l, "s:cancel"))
	deferred := false
	stopOnce := func() {
		if deferred {
			return
		}
		deferred = true
		stopSpinner()
	}
	defer stopOnce()

	client := t.immich.WithKey(apiKey)
	assets, total, err := client.SmartSearch(searchCtx, query, limit, 0)
	if t.searchStopped(searchCtx) {
		return
	}
	if err != nil {
		stopOnce()
		t.logger.Warn("smart search failed", "tg_id", user.TgID, "err", err)
		t.editSearchStatus(ctx, status,
			l.T("search.failed"), closeKeyboard(l))
		return
	}
	if len(assets) == 0 {
		stopOnce()
		t.editSearchStatus(ctx, status,
			l.T("search.nothing", esc(truncateRunes(query, 80))), closeKeyboard(l))
		return
	}

	thumbs := make([][]byte, len(assets))
	for i, asset := range assets {
		if searchCtx.Err() != nil {
			return
		}
		data, thumbErr := client.DownloadThumbnail(searchCtx, asset.ID)
		if thumbErr != nil {
			t.logger.Debug("thumbnail failed", "asset_id", asset.ID, "err", thumbErr)
			continue
		}
		thumbs[i] = data
	}
	if t.searchStopped(searchCtx) {
		return
	}

	stopSpinner()

	summary := l.T("search.found", esc(truncateRunes(query, 60)), total, len(assets))
	t.editSearchStatus(ctx, status, summary, closeKeyboard(l))

	t.sendSearchMedia(ctx, chatID, threadID, assets, thumbs)
}

func (t *Bot) searchStopped(ctx context.Context) bool {
	return ctx.Err() != nil
}

func (t *Bot) editSearchStatus(ctx context.Context, status *models.Message, text string, markup models.ReplyMarkup) {
	if status == nil {
		return
	}
	_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:             status.Chat.ID,
		MessageID:          status.ID,
		Text:               text,
		ParseMode:          models.ParseModeHTML,
		ReplyMarkup:        markup,
		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "not modified") {
		t.logger.Debug("edit search status failed", "err", err)
	}
}

func (t *Bot) startSearchSpinner(ctx context.Context, status *models.Message, text string, markup models.ReplyMarkup) func() {
	if status == nil {
		return func() {}
	}

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		_, _ = t.api.SendChatAction(ctx, &bot.SendChatActionParams{
			ChatID: status.Chat.ID,
			Action: models.ChatActionTyping,
		})

		i := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2500 * time.Millisecond):
			}
			i++
			// tg drops the inline keyboard on any text edit without reply_markup
			t.editSearchStatus(ctx, status, frames[i%len(frames)]+" "+text, markup)
			_, _ = t.api.SendChatAction(ctx, &bot.SendChatActionParams{
				ChatID: status.Chat.ID,
				Action: models.ChatActionTyping,
			})
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

func (t *Bot) sendSearchMedia(ctx context.Context, chatID any, threadID int,
	assets []immich.SearchAsset, thumbs [][]byte) {
	for start := 0; start < len(assets); start += searchPageSize {
		end := start + searchPageSize
		if end > len(assets) {
			end = len(assets)
		}

		media := make([]models.InputMedia, 0, end-start)
		var single []byte
		for i := start; i < end; i++ {
			if len(thumbs[i]) == 0 {
				continue
			}
			if single == nil {
				single = thumbs[i]
			}
			media = append(media, &models.InputMediaPhoto{
				Media:           fmt.Sprintf("attach://thumb%d.jpg", i),
				MediaAttachment: bytes.NewReader(thumbs[i]),
			})
		}

		if len(media) == 0 {
			continue
		}
		if len(media) == 1 {
			t.sendSearchPhoto(ctx, chatID, threadID, single)
			continue
		}

		params := &bot.SendMediaGroupParams{ChatID: chatID, Media: media}
		if threadID != 0 {
			params.MessageThreadID = threadID
		}
		if _, err := t.api.SendMediaGroup(ctx, params); err != nil {
			t.logger.Warn("send media group failed", "err", err)
		}
	}
}

func (t *Bot) sendSearchPhoto(ctx context.Context, chatID any, threadID int, data []byte) {
	params := &bot.SendPhotoParams{
		ChatID: chatID,
		Photo: &models.InputFileUpload{
			Filename: "preview.jpg",
			Data:     bytes.NewReader(data),
		},
	}
	if threadID != 0 {
		params.MessageThreadID = threadID
	}
	if _, err := t.api.SendPhoto(ctx, params); err != nil {
		t.logger.Warn("send search photo failed", "err", err)
	}
}
