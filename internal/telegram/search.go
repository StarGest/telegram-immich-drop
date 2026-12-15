package telegram

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const searchPageSize = 10

func (t *Bot) handleSearch(ctx context.Context, msg *models.Message, user db.User, query string, status *models.Message) {
	query = strings.TrimSpace(query)
	if query == "" && msg.Location == nil {
		t.searchMu.Lock()
		t.dropSearchLocked(user.TgID)
		t.searchMu.Unlock()
		t.askSearchQuery(ctx, msg, user)
		return
	}
	t.clearPending(ctx, user.TgID)
	s := &searchSession{query: query, seen: make(map[string]bool)}
	if msg.Location != nil {
		s.lat, s.lon = msg.Location.Latitude, msg.Location.Longitude
		s.radius = searchRadii[0]
	}
	if status == nil {
		status = t.sendSearchStatus(ctx, t.loc(user), msg, s.progress(t.loc(user)))
	}
	if status == nil {
		return
	}
	s.messageID = status.ID
	t.searchMu.Lock()
	defer t.searchMu.Unlock()
	t.dropSearchLocked(user.TgID)
	t.searches[user.TgID] = s
	t.startPageLocked(user, s, status)
}

func (s *searchSession) progress(l *i18n.Locale) string {
	if s.radius > 0 {
		return l.T("search.geo_searching", radiusLabel(l, s.radius))
	}
	return l.T("search.searching", esc(truncateRunes(s.query, 80)))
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
	if sent == nil {
		return
	}
	id := int64(sent.ID)
	pending.PromptMessageID = &id
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set search pending failed", "tg_id", user.TgID, "err", err)
	}
}

func (t *Bot) applySearchInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) {
	query := strings.TrimSpace(msg.Text)
	if query == "" && msg.Location == nil {
		return
	}
	t.deleteInputMessage(ctx, msg)

	var status *models.Message
	if pending.PromptMessageID != nil {
		status = &models.Message{ID: int(*pending.PromptMessageID), Chat: models.Chat{ID: msg.Chat.ID}}
	}
	t.handleSearch(ctx, msg, user, query, status)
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

func (t *Bot) runSearchPage(ctx, parent context.Context, user db.User, s *searchSession, status *models.Message) *models.Message {
	l := t.loc(user)
	text := s.progress(l)
	markup := cancelKeyboard(l, "s:cancel")
	t.editSearchStatus(ctx, status, text, markup)
	stop := sync.OnceFunc(t.startSearchSpinner(ctx, status, text, markup))
	defer stop()
	key, err := t.userAPIKey(user)
	if err != nil {
		stop()
		t.editSearchStatus(parent, status, l.T("search.connect_immich"), closeKeyboard(l))
		return nil
	}
	client := t.immich.WithKey(key)
	err = s.load(ctx, client, user.ImmichUserID)
	n := min(searchPageSize, len(s.ids))
	if err == nil && n > 0 {
		var sent int
		sent, err = t.sendSearchMedia(ctx, client, status.Chat.ID, status.MessageThreadID, s.ids[:n])
		s.ids = s.ids[n:]
		s.shown += sent
		s.skipped += n - sent
	}
	stop()
	if ctx.Err() == context.Canceled {
		return nil
	}
	if err != nil || ctx.Err() != nil {
		t.logger.Warn("search error", "tg_id", user.TgID, "timeout", ctx.Err() != nil, "error_type", fmt.Sprintf("%T", err))
		t.editSearchStatus(parent, status, l.T("search.failed"), closeKeyboard(l))
		return nil
	}
	summary, buttons := s.summary(l, n == 0)
	next, err := t.api.SendMessage(ctx, &bot.SendMessageParams{ChatID: status.Chat.ID, MessageThreadID: status.MessageThreadID, Text: summary, ParseMode: models.ParseModeHTML, ReplyMarkup: buttons, LinkPreviewOptions: noLinkPreview()})
	if err != nil {
		t.editSearchStatus(parent, status, l.T("search.failed"), closeKeyboard(l))
		return nil
	}
	return next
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

func (t *Bot) sendSearchMedia(ctx context.Context, client *immich.Client, chatID int64, threadID int, ids []string) (int, error) {
	media := make([]models.InputMedia, 0, len(ids))
	var single *os.File
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		f, err := os.CreateTemp("", "search-*.jpg")
		if err != nil {
			return 0, err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if err := client.DownloadThumbnail(ctx, id, f); err != nil {
			continue
		}
		if _, err := f.Seek(0, 0); err != nil {
			return 0, err
		}
		single = f
		media = append(media, &models.InputMediaPhoto{Media: fmt.Sprintf("attach://thumb%d.jpg", i), MediaAttachment: f})
	}
	switch len(media) {
	case 0:
		return 0, ctx.Err()
	case 1:
		_, err := t.api.SendPhoto(ctx, &bot.SendPhotoParams{ChatID: chatID, MessageThreadID: threadID, Photo: &models.InputFileUpload{Filename: "preview.jpg", Data: single}})
		return 1, err
	default:
		_, err := t.api.SendMediaGroup(ctx, &bot.SendMediaGroupParams{ChatID: chatID, MessageThreadID: threadID, Media: media})
		return len(media), err
	}
}
