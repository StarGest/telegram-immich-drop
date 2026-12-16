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
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

const searchPageSize = 10

func (t *Bot) handleSearch(ctx context.Context, msg *models.Message, user db.User, query string, status *models.Message) {
	query = strings.TrimSpace(query)
	t.closeSearch(ctx, user.TgID, 0, false)
	if query == "" && msg.Location == nil {
		t.askSearchQuery(ctx, msg, user)
		return
	}
	s := &searchSession{query: query, seen: make(map[string]bool)}
	if msg.Location != nil {
		s.lat, s.lon = msg.Location.Latitude, msg.Location.Longitude
		s.radius = searchRadii[0]
	} else if link := maps.FirstLink(query); link != nil {
		s.query = ""
		s.link = link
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
	if s.link != nil {
		return l.T("search.link_wait")
	}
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
		ExpiresAt: time.Now().Add(5 * time.Minute).Unix(),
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
	if pending.PromptMessageID == nil {
		return
	}
	if ok, err := t.db.TakeSearchPrompt(ctx, user.TgID, *pending.PromptMessageID); err != nil || !ok {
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
	if s.link != nil {
		point, ok := s.link.Resolve(ctx)
		if !ok {
			stop()
			if ctx.Err() == nil {
				t.editSearchStatus(ctx, status, l.T("search.link_failed"), closeKeyboard(l))
			}
			return nil
		}
		s.lat, s.lon = point.Lat, point.Lon
		s.radius = searchRadii[0]
		s.link = nil
	}
	if s.radius > 0 && s.place == "" {
		label := fmt.Sprintf("%.6f, %.6f", s.lat, s.lon)
		if t.geocoder != nil {
			lookup, cancel := context.WithTimeout(ctx, 3*time.Second)
			name, e := t.geocoder.Reverse(lookup, key, user.Lang, s.lat, s.lon)
			cancel()
			if e == nil && strings.TrimSpace(name) != "" {
				label = truncateRunes(name, 180)
			}
		}
		s.place = fmt.Sprintf(`<a href="%s">%s</a>`, esc(maps.URL(user.MapProvider, s.lat, s.lon)), esc(label))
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
	s.finalText = ""
	if s.shown > 0 {
		s.finalText = s.resultText(l)
	}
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

func (t *Bot) dismissPrompt(ctx context.Context, p db.PendingInput) {
	if p.PromptMessageID == nil {
		return
	}
	if ok, err := t.db.TakeSearchPrompt(ctx, p.TgID, *p.PromptMessageID); err == nil && ok {
		t.deleteInputMessage(ctx, &models.Message{ID: int(*p.PromptMessageID), Chat: models.Chat{ID: p.TgID}})
	}
}
func (t *Bot) watchSearchPrompts(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		prompts, err := t.db.ExpiredSearchPrompts(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			t.logger.Warn("expired search prompts", "err", err)
		}
		for _, p := range prompts {
			t.dismissPrompt(ctx, p)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
