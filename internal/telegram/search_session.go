package telegram

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
	"github.com/go-telegram/bot/models"
)

const searchTTL = 15 * time.Minute

var searchRadii = []int{100, 250, 500, 1000, 2000, 5000}

type searchSession struct {
	// searchMu protects the active message and the handoff between page workers
	messageID                   int
	place, finalText, published string
	cancel                      context.CancelFunc
	timer                       *time.Timer
	expires                     time.Time

	query          string
	link           *maps.Link
	lat, lon       float64
	radius         int
	page           int
	hasNext        bool
	ids            []string
	seen           map[string]bool
	shown, skipped int
}

func (t *Bot) dropSearchLocked(id int64) {
	s := t.searches[id]
	if s == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	delete(t.searches, id)
}

func (t *Bot) handleSearchCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) string {
	msg := cq.Message.Message
	id := user.TgID
	expired := t.loc(user).T("search.expired")
	if msg == nil || msg.Chat.ID != id {
		return expired
	}
	if action == "pcancel" {
		mid := int64(msg.ID)
		t.dismissPrompt(ctx, db.PendingInput{TgID: id, PromptMessageID: &mid})
		return ""
	}
	if action == "cancel" {
		t.closeSearch(ctx, id, msg.ID, false)
		return ""
	}
	t.searchMu.Lock()
	s := t.searches[id]
	if s == nil || s.messageID != msg.ID || (s.cancel == nil && !time.Now().Before(s.expires)) {
		t.searchMu.Unlock()
		return expired
	}
	if s.cancel != nil {
		t.searchMu.Unlock()
		return ""
	}
	if action != "more" {
		r, err := strconv.Atoi(action)
		if err != nil || s.radius == 0 || r <= s.radius || !slices.Contains(searchRadii, r) || len(s.ids) > 0 {
			t.searchMu.Unlock()
			return expired
		}
		s.radius = r
	} else if len(s.ids) == 0 {
		t.searchMu.Unlock()
		return expired
	}
	s.timer.Stop()
	t.startPageLocked(user, s, msg)
	t.searchMu.Unlock()
	return ""
}

func (t *Bot) startPageLocked(user db.User, s *searchSession, status *models.Message) {
	ctx, cancel := context.WithTimeout(t.workCtx, 90*time.Second)
	s.cancel = cancel
	t.spawn(func(parent context.Context) {
		defer cancel()
		next := t.runSearchPage(ctx, parent, user, s, status)
		t.searchMu.Lock()
		id := user.TgID
		if t.searches[id] != s {
			t.searchMu.Unlock()
			if next != nil {
				t.deleteInputMessage(parent, next)
			}
			return
		}
		if next == nil {
			t.dropSearchLocked(id)
			t.searchMu.Unlock()
			return
		}
		s.messageID = next.ID
		s.published = s.finalText
		s.cancel = nil
		s.expires = time.Now().Add(searchTTL)
		mid := next.ID
		s.timer = time.AfterFunc(searchTTL, func() { t.spawn(func(ctx context.Context) { t.closeSearch(ctx, id, mid, true) }) })
		t.searchMu.Unlock()
		t.deleteInputMessage(parent, status)
	})
}

func (s *searchSession) load(ctx context.Context, c *immich.Client, owner string) error {
	if s.radius > 0 {
		if len(s.ids) > 0 {
			return nil
		}
		ids, err := c.NearbyPhotos(ctx, owner, s.lat, s.lon, s.radius)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !s.seen[id] {
				s.ids = append(s.ids, id)
				s.seen[id] = true
			}
		}
		return nil
	}
	// keep one page ahead so the last button shows the actual remaining count
	for len(s.ids) <= searchPageSize && (s.page == 0 || s.hasNext) {
		s.page++
		res, err := c.SmartSearchPage(ctx, immich.SmartSearchParams{Query: s.query, Size: 2 * searchPageSize, Page: s.page})
		if err != nil {
			return err
		}
		before := len(s.ids)
		for _, a := range res.Items {
			if a.ID != "" && !s.seen[a.ID] && !a.IsTrashed {
				s.ids = append(s.ids, a.ID)
				s.seen[a.ID] = true
			}
		}
		s.hasNext = res.HasNext && len(s.ids) > before
	}
	return nil
}

func (t *Bot) closeSearch(ctx context.Context, id int64, mid int, expired bool) {
	t.searchMu.Lock()
	s := t.searches[id]
	if s == nil || mid != 0 && s.messageID != mid || expired && s.cancel != nil {
		t.searchMu.Unlock()
		return
	}
	msg := &models.Message{ID: s.messageID, Chat: models.Chat{ID: id}}
	text := s.published
	t.dropSearchLocked(id)
	t.searchMu.Unlock()
	if text == "" {
		t.deleteInputMessage(ctx, msg)
		return
	}
	t.editSearchStatus(ctx, msg, text, nil)
}
func (s *searchSession) resultText(l *i18n.Locale) string {
	if s.radius > 0 {
		return l.T("search.geo_found", s.place, radiusLabel(l, s.radius), s.shown, len(s.seen))
	}
	return l.T("search.found", esc(truncateRunes(s.query, 180)), s.shown)
}
func (s *searchSession) summary(l *i18n.Locale, empty bool) (string, *models.InlineKeyboardMarkup) {
	text := s.resultText(l)
	if empty && s.radius > 0 {
		text = l.T("search.geo_empty", s.place, radiusLabel(l, s.radius))
	} else if empty && s.shown == 0 {
		text = l.T("search.nothing", esc(truncateRunes(s.query, 180)))
	}
	if s.skipped > 0 {
		text += "\n" + l.T("search.skipped", s.skipped)
	}
	var rows [][]models.InlineKeyboardButton
	if len(s.ids) > 0 {
		rows = append(rows, btn(l.T("search.more", min(searchPageSize, len(s.ids))), "s:more"))
	} else if s.radius > 0 && s.radius < searchRadii[len(searchRadii)-1] {
		text += "\n\n" + l.T("search.expand")
		var row []models.InlineKeyboardButton
		for _, r := range searchRadii {
			if r <= s.radius {
				continue
			}
			if r == 1000 && len(row) > 0 {
				rows = append(rows, row)
				row = nil
			}
			row = append(row, models.InlineKeyboardButton{Text: radiusLabel(l, r), CallbackData: fmt.Sprintf("s:%d", r)})
		}
		rows = append(rows, row)
	}
	rows = append(rows, btn(l.T("common.btn_close"), "s:cancel"))
	return text, kb(rows...)
}
