package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

const (
	inlineCacheTTL = 60 * time.Second
	inlineCacheMax = 500
	// unknown users get the same empty answer, tg can keep it for a while
	inlineDenyCacheTime = 3600
)

type slotSet struct {
	mu     sync.Mutex
	seq    uint64
	cancel map[int64]slot
}

type slot struct {
	seq    uint64
	cancel context.CancelFunc
}

func newSlotSet() slotSet {
	return slotSet{cancel: make(map[int64]slot)}
}

// a newer query of the same user cancels the previous one
func (s *slotSet) begin(parent context.Context, id int64, timeout time.Duration) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(parent, timeout)

	s.mu.Lock()
	s.seq++
	seq := s.seq
	prev := s.cancel[id]
	s.cancel[id] = slot{seq: seq, cancel: cancel}
	s.mu.Unlock()
	if prev.cancel != nil {
		prev.cancel()
	}

	return ctx, func() {
		cancel()
		s.mu.Lock()
		if s.cancel[id].seq == seq {
			delete(s.cancel, id)
		}
		s.mu.Unlock()
	}
}

type inlineEntry struct {
	page immich.SearchPage
	at   time.Time
}

type inlineCache struct {
	mu sync.Mutex
	m  map[string]inlineEntry
}

func (c *inlineCache) get(key string, now time.Time) (immich.SearchPage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || now.Sub(e.at) > inlineCacheTTL {
		return immich.SearchPage{}, false
	}
	return e.page, true
}

func (c *inlineCache) put(key string, page immich.SearchPage, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string]inlineEntry)
	}
	if len(c.m) >= inlineCacheMax {
		for k, e := range c.m {
			if now.Sub(e.at) > inlineCacheTTL {
				delete(c.m, k)
			}
		}
		if len(c.m) >= inlineCacheMax {
			clear(c.m)
		}
	}
	c.m[key] = inlineEntry{page: page, at: now}
}

func (t *Bot) handleInlineQuery(ctx context.Context, iq *models.InlineQuery) {
	if iq.From == nil {
		return
	}
	user, ok, err := t.db.User(ctx, iq.From.ID)
	if err != nil {
		t.logger.Error("inline user lookup failed", "tg_id", iq.From.ID, "err", err)
		return
	}
	if !ok || (!user.IsAllowed && !t.cfg.IsAdmin(user.TgID)) {
		t.answerInline(ctx, iq, nil, inlineAnswer{cacheTime: inlineDenyCacheTime, personal: true})
		return
	}

	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.answerInline(ctx, iq, nil, inlineAnswer{})
		return
	}

	query := strings.TrimSpace(iq.Query)
	if len([]rune(query)) < t.cfg.InlineMinQueryLen {
		t.answerInline(ctx, iq, nil, inlineAnswer{})
		return
	}
	page, ok := parseInlineOffset(iq.Offset)
	if !ok {
		t.answerInline(ctx, iq, nil, inlineAnswer{})
		return
	}

	size := inlinePageSize(t.cfg.InlinePageSize, t.cfg.InlineMaxResults, page)
	if size <= 0 {
		t.answerInline(ctx, iq, nil, inlineAnswer{})
		return
	}

	now := time.Now()
	key := fmt.Sprintf("%d|%d|%s", user.TgID, page, query)
	res, cached := t.inlineCache.get(key, now)
	if !cached {
		sctx, done := t.inlineSlots.begin(ctx, user.TgID, t.cfg.InlineQueryTimeout)
		defer done()

		res, err = t.immich.WithKey(apiKey).SmartSearchPage(sctx, immich.SmartSearchParams{
			Query: query, Size: size, Page: page, WithExif: true,
		})
		if err != nil {
			t.inlineSearchFailed(ctx, iq, l, user, sctx, err)
			return
		}
		t.inlineCache.put(key, res, now)
	}

	results := t.inlineResults(l, user.TgID, res.Items, now)
	next := ""
	if res.HasNext && len(res.Items) >= size && page*t.cfg.InlinePageSize < t.cfg.InlineMaxResults {
		next = strconv.Itoa(page + 1)
	}
	t.answerInline(ctx, iq, results, inlineAnswer{nextOffset: next, personal: true, cacheTime: t.inlineCacheTime()})
}

func (t *Bot) inlineSearchFailed(ctx context.Context, iq *models.InlineQuery, l *i18n.Locale,
	user db.User, sctx context.Context, err error) {
	// superseded by a newer query, nobody waits for this answer
	if errors.Is(sctx.Err(), context.Canceled) {
		return
	}
	t.logger.Warn("inline search failed", "tg_id", user.TgID, "err", err)
	t.answerInline(ctx, iq, nil, inlineAnswer{button: inlineButton(l.T("inline.failed"), "inline")})
}

// the same sizes that /search works with: page n covers items (n-1)*page..n*page
func inlinePageSize(pageSize, maxResults, page int) int {
	return min(pageSize, maxResults-(page-1)*pageSize)
}

func parseInlineOffset(raw string) (int, bool) {
	if raw == "" {
		return 1, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 1000 {
		return 0, false
	}
	return n, true
}

func (t *Bot) inlineCacheTime() int {
	if t.cfg.Debug {
		return 0
	}
	return int(t.cfg.InlineCacheTime / time.Second)
}

type inlineAnswer struct {
	nextOffset string
	personal   bool
	cacheTime  int
	button     *models.InlineQueryResultsButton
}

func inlineButton(text, param string) *models.InlineQueryResultsButton {
	return &models.InlineQueryResultsButton{Text: text, StartParameter: param}
}

func (t *Bot) answerInline(ctx context.Context, iq *models.InlineQuery, results []models.InlineQueryResult, a inlineAnswer) {
	if results == nil {
		results = []models.InlineQueryResult{}
	}
	_, err := t.api.AnswerInlineQuery(ctx, &bot.AnswerInlineQueryParams{
		InlineQueryID: iq.ID,
		Results:       results,
		CacheTime:     a.cacheTime,
		DisableCache:  a.cacheTime == 0,
		IsPersonal:    a.personal || a.button != nil,
		NextOffset:    a.nextOffset,
		Button:        a.button,
	})
	if err != nil {
		t.logger.Debug("answer inline failed", "err", err)
	}
}

func (t *Bot) inlineResults(l *i18n.Locale, uid int64, assets []immich.SearchAsset, now time.Time) []models.InlineQueryResult {
	results := make([]models.InlineQueryResult, 0, len(assets))
	for _, a := range assets {
		if a.IsTrashed || (a.Type != "IMAGE" && a.Type != "VIDEO") {
			continue
		}
		id, err := medialink.ParseUUID(a.ID)
		if err != nil {
			continue
		}

		link := func(base, prefix string, kind medialink.Kind, ttl time.Duration, ext string) string {
			return base + prefix + t.signer.Sign(kind, uid, id, ttl, now) + ext
		}
		media, ttl := t.cfg.MediaPublicURL, t.cfg.MediaLinkTTL
		thumb := link(media, "/m/", medialink.KindThumb, ttl, ".jpg")
		markup := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
			Text: l.T("inline.original"),
			URL:  link(t.cfg.OriginalPublicURL, "/o/", medialink.KindOriginal, t.cfg.OriginalLinkTTL, ""),
		}}}}
		title := truncateRunes(a.OriginalFileName, 64)

		if a.Type == "VIDEO" && t.inlineVideoFits(a) {
			results = append(results, &models.InlineQueryResultVideo{
				ID:            a.ID,
				VideoURL:      link(media, "/m/", medialink.KindVideo, ttl, ".mp4"),
				MimeType:      "video/mp4",
				ThumbnailURL:  thumb,
				Title:         title,
				Description:   videoInfo(a),
				VideoDuration: a.DurationMs / 1000,
				ReplyMarkup:   markup,
			})
			continue
		}

		photo := &models.InlineQueryResultPhoto{
			ID:           a.ID,
			PhotoURL:     link(media, "/m/", medialink.KindPreview, ttl, ".jpg"),
			ThumbnailURL: thumb,
			Title:        title,
			ReplyMarkup:  markup,
		}
		if a.Type == "VIDEO" {
			photo.Caption = l.T("inline.video_caption", videoInfo(a))
		}
		results = append(results, photo)
	}
	return results
}

// tg fetches video_url itself and gives up on big files; no size means no way to tell
func (t *Bot) inlineVideoFits(a immich.SearchAsset) bool {
	if a.FileSize <= 0 || a.FileSize > int64(t.cfg.InlineVideoMaxMB)<<20 {
		return false
	}
	return a.MimeType == "video/mp4" || a.MimeType == "video/quicktime"
}

func videoInfo(a immich.SearchAsset) string {
	var parts []string
	if s := a.DurationMs / 1000; s > 0 {
		parts = append(parts, fmt.Sprintf("%d:%02d", s/60, s%60))
	}
	if a.FileSize > 0 {
		parts = append(parts, fmt.Sprintf("%.1f MB", float64(a.FileSize)/(1<<20)))
	}
	return strings.Join(parts, ", ")
}
