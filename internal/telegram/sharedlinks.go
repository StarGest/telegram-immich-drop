package telegram

import (
	"context"
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const defaultLinkTTL = 30 * 24 * time.Hour

var slugRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type expiryOption struct {
	Code string
	Key  string
	Dur  time.Duration
}

// zero duration means no expiry
var expiryOptions = []expiryOption{
	{"1h", "am.exp_1h", time.Hour},
	{"1d", "am.exp_1d", 24 * time.Hour},
	{"7d", "am.exp_7d", 7 * 24 * time.Hour},
	{"30d", "am.exp_30d", 30 * 24 * time.Hour},
	{"90d", "am.exp_90d", 90 * 24 * time.Hour},
	{"1y", "am.exp_1y", 365 * 24 * time.Hour},
	{"never", "am.exp_never", 0},
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu",
	'я': "ya", 'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
}

func slugBase(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		var part string
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			part = string(r)
		default:
			part = translit[r]
		}
		if part == "" {
			if b.Len() > 0 {
				dash = true
			}
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteString(part)
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	return out
}

// the random tail keeps two albums with one name apart and makes the address harder to guess
func newSlug(name string) string {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	tail := make([]byte, 4)
	_, _ = rand.Read(tail)
	for i := range tail {
		tail[i] = alphabet[int(tail[i])%len(alphabet)]
	}
	base := slugBase(name)
	if base == "" {
		base = "album"
	}
	return base + "-" + string(tail)
}

func (t *Bot) linkBase(ctx context.Context, c *immich.Client) string {
	if t.cfg.ImmichPublicURL != "" {
		return t.cfg.ImmichPublicURL
	}
	domain, err := c.ExternalDomain(ctx)
	if err != nil {
		t.logger.Debug("external domain failed", "err", err)
		return ""
	}
	return domain
}

func linkAlbumID(link immich.SharedLink, fallback string) string {
	if link.Album != nil && link.Album.ID != "" {
		return link.Album.ID
	}
	return fallback
}

func (t *Bot) handleLinkCallback(ctx context.Context, s *amSession, cq *models.CallbackQuery, action, arg string) {
	l := s.l
	switch action {
	case "links":
		t.amLinks(ctx, s, arg, "")
		return
	case "lnew":
		t.amNewLink(ctx, s, arg)
		return
	}

	// the rest act on one link, flag and expiry buttons carry a code before the id
	code := ""
	if action == "lf" || action == "lx" {
		code, arg, _ = strings.Cut(arg, ":")
	}
	link, err := s.c.SharedLink(ctx, arg)
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_to_list"), "am:list:0")))
		return
	}
	albumID := linkAlbumID(link, s.user.AlbumCtx)

	switch action {
	case "l":
		t.amLink(ctx, s, link, "")
	case "lf":
		switch code {
		case "m":
			link.ShowMetadata = !link.ShowMetadata
		case "d":
			link.AllowDownload = !link.AllowDownload
		case "u":
			link.AllowUpload = !link.AllowUpload
		default:
			return
		}
		t.amSaveLink(ctx, s, link, nil, "")
	case "lexp":
		rows := [][]models.InlineKeyboardButton{}
		row := []models.InlineKeyboardButton{}
		for _, o := range expiryOptions {
			row = append(row, models.InlineKeyboardButton{Text: l.T(o.Key), CallbackData: "am:lx:" + o.Code + ":" + link.ID})
			if len(row) == 3 {
				rows = append(rows, row)
				row = nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
		rows = append(rows,
			btn(l.T("am.exp_custom"), "am:lxc:"+link.ID),
			btn(l.T("am.btn_back"), "am:l:"+link.ID),
		)
		s.show(l.T("am.expiry_pick"), kb(rows...))
	case "lx":
		for _, o := range expiryOptions {
			if o.Code != code {
				continue
			}
			link.ExpiresAt = nil
			if o.Dur > 0 {
				at := time.Now().Add(o.Dur)
				link.ExpiresAt = &at
			}
			t.amSaveLink(ctx, s, link, nil, "")
		}
	case "lxc":
		t.amLinkAsk(ctx, cq, s, albumID, link.ID, db.PendingLinkExpiry, l.T("am.ask_expiry"),
			kb(btn(l.T("am.btn_cancel"), "am:l:"+link.ID)))
	case "lpw":
		rows := [][]models.InlineKeyboardButton{}
		if link.Password != nil {
			rows = append(rows, btn(l.T("am.btn_password_clear"), "am:lpwclr:"+link.ID))
		}
		rows = append(rows, btn(l.T("am.btn_cancel"), "am:l:"+link.ID))
		t.amLinkAsk(ctx, cq, s, albumID, link.ID, db.PendingLinkPassword, l.T("am.ask_password"), kb(rows...))
	case "lpwclr":
		empty := ""
		t.amSaveLink(ctx, s, link, &empty, "")
	case "ld":
		rows := [][]models.InlineKeyboardButton{}
		if link.Description != nil && *link.Description != "" {
			rows = append(rows, btn(l.T("am.btn_link_desc_clear"), "am:ldclr:"+link.ID))
		}
		rows = append(rows, btn(l.T("am.btn_cancel"), "am:l:"+link.ID))
		t.amLinkAsk(ctx, cq, s, albumID, link.ID, db.PendingLinkDesc, l.T("am.ask_link_desc"), kb(rows...))
	case "ldclr":
		link.Description = nil
		t.amSaveLink(ctx, s, link, nil, "")
	case "ls":
		current := l.T("am.no")
		if link.Slug != nil && *link.Slug != "" {
			current = "<code>" + esc(*link.Slug) + "</code>"
		}
		rows := [][]models.InlineKeyboardButton{btn(l.T("am.btn_slug_random"), "am:lsr:"+link.ID)}
		if link.Slug != nil {
			rows = append(rows, btn(l.T("am.btn_slug_clear"), "am:lsclr:"+link.ID))
		}
		rows = append(rows, btn(l.T("am.btn_cancel"), "am:l:"+link.ID))
		t.amLinkAsk(ctx, cq, s, albumID, link.ID, db.PendingLinkSlug, l.T("am.ask_slug", current), kb(rows...))
	case "lsr":
		name := ""
		if album, err := s.c.GetAlbum(ctx, albumID); err == nil {
			name = album.AlbumName
		}
		for range 3 {
			slug := newSlug(name)
			link.Slug = &slug
			saved, err := s.c.UpdateSharedLink(ctx, link, nil)
			if errors.Is(err, immich.ErrSlugTaken) {
				continue
			}
			if err != nil {
				s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:l:"+link.ID)))
				return
			}
			t.amLink(ctx, s, saved, "")
			return
		}
		s.show(l.T("am.slug_taken_short"), kb(btn(l.T("am.btn_back"), "am:l:"+link.ID)))
	case "lsclr":
		link.Slug = nil
		t.amSaveLink(ctx, s, link, nil, "")
	case "ldel":
		s.show(l.T("am.link_delete_ask"), kb(
			btn(l.T("am.btn_link_delete_yes"), "am:ldely:"+link.ID),
			btn(l.T("am.btn_back"), "am:l:"+link.ID),
		))
	case "ldely":
		if err := s.c.DeleteSharedLink(ctx, link.ID); err != nil {
			s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:l:"+link.ID)))
			return
		}
		t.amLinks(ctx, s, albumID, l.T("am.link_deleted"))
	default:
		s.show(l.T("cb.unknown_action"), nil)
	}
}

func (t *Bot) amLinkAsk(ctx context.Context, cq *models.CallbackQuery, s *amSession, albumID, linkID, kind, text string, markup *models.InlineKeyboardMarkup) {
	t.setAlbumCtx(ctx, s.user, albumID)
	if err := t.db.SetLinkCtx(ctx, s.user.TgID, linkID); err != nil {
		t.logger.Warn("set link ctx failed", "tg_id", s.user.TgID, "err", err)
	}
	t.amAsk(ctx, cq, s.user, kind, text, markup)
}

func (t *Bot) amSaveLink(ctx context.Context, s *amSession, link immich.SharedLink, password *string, prefix string) {
	saved, err := s.c.UpdateSharedLink(ctx, link, password)
	if err != nil {
		s.show(t.amErr(s.l, err), kb(btn(s.l.T("am.btn_back"), "am:l:"+link.ID)))
		return
	}
	t.amLink(ctx, s, saved, prefix)
}

func (t *Bot) amLinks(ctx context.Context, s *amSession, albumID, prefix string) {
	l := s.l
	album, ok := t.amOwned(ctx, s, albumID)
	if !ok {
		return
	}
	t.setAlbumCtx(ctx, s.user, album.ID)
	links, err := s.c.AlbumLinks(ctx, album.ID)
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:o:"+album.ID)))
		return
	}

	now := time.Now()
	rows := [][]models.InlineKeyboardButton{}
	for i, link := range links {
		label := l.T("am.link_label", i+1)
		if link.Slug != nil && *link.Slug != "" {
			label = *link.Slug
		}
		rows = append(rows, btn(truncateRunes(label, 32)+", "+linkExpiryShort(l, link, now), "am:l:"+link.ID))
	}
	text := l.T("am.links", esc(album.AlbumName))
	if len(links) == 0 {
		text += l.T("am.links_none")
	}
	rows = append(rows,
		btn(l.T("am.btn_new_link"), "am:lnew:"+album.ID),
		btn(l.T("am.btn_back"), "am:o:"+album.ID),
	)
	s.show(prefix+text, kb(rows...))
}

func linkExpiryShort(l *i18n.Locale, link immich.SharedLink, now time.Time) string {
	switch {
	case link.ExpiresAt == nil:
		return l.T("am.link_never_short")
	case link.ExpiresAt.Before(now):
		return l.T("am.link_expired_short")
	default:
		return l.T("am.link_until_short", link.ExpiresAt.In(time.Local).Format("02.01.2006"))
	}
}

func (t *Bot) amNewLink(ctx context.Context, s *amSession, albumID string) {
	l := s.l
	album, ok := t.amOwned(ctx, s, albumID)
	if !ok {
		return
	}
	at := time.Now().Add(defaultLinkTTL)
	link := immich.SharedLink{ExpiresAt: &at, ShowMetadata: true, AllowDownload: true}
	for range 3 {
		slug := newSlug(album.AlbumName)
		link.Slug = &slug
		created, err := s.c.CreateAlbumLink(ctx, album.ID, link)
		if errors.Is(err, immich.ErrSlugTaken) {
			continue
		}
		if err != nil {
			s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:links:"+album.ID)))
			return
		}
		if created.Album == nil {
			created.Album = &struct {
				ID string `json:"id"`
			}{ID: album.ID}
		}
		t.amLink(ctx, s, created, l.T("am.link_created"))
		return
	}
	s.show(l.T("am.slug_taken_short"), kb(btn(l.T("am.btn_back"), "am:links:"+album.ID)))
}

func (t *Bot) amLink(ctx context.Context, s *amSession, link immich.SharedLink, prefix string) {
	l := s.l
	now := time.Now()

	addr := l.T("am.link_no_base", esc(link.Key))
	if u := link.URL(t.linkBase(ctx, s.c)); u != "" {
		addr = "<code>" + esc(u) + "</code>"
	}

	expiry := l.T("am.expires_never")
	if link.ExpiresAt != nil {
		when := link.ExpiresAt.In(time.Local).Format("02.01.2006 15:04")
		if link.ExpiresAt.Before(now) {
			expiry = l.T("am.expired", when)
		} else {
			expiry = l.T("am.expires_at", when, humanLeft(l, link.ExpiresAt.Sub(now)))
		}
	}
	password := l.T("am.no")
	if link.Password != nil {
		password = l.T("am.yes")
	}
	desc := l.T("am.no")
	if link.Description != nil && *link.Description != "" {
		desc = esc(*link.Description)
	}
	slug := l.T("am.no")
	hasSlug := link.Slug != nil && *link.Slug != ""
	if hasSlug {
		slug = "<code>" + esc(*link.Slug) + "</code>"
	}

	text := prefix + l.T("am.link", addr, expiry, password, desc, slug)
	if hasSlug && link.Password == nil {
		text += l.T("am.slug_warn")
	}

	flag := func(on bool, key, code string) []models.InlineKeyboardButton {
		mark := "⬜ "
		if on {
			mark = "✅ "
		}
		return btn(mark+l.T(key), "am:lf:"+code+":"+link.ID)
	}
	s.show(text, kb(
		[]models.InlineKeyboardButton{
			{Text: l.T("am.btn_expiry"), CallbackData: "am:lexp:" + link.ID},
			{Text: l.T("am.btn_password"), CallbackData: "am:lpw:" + link.ID},
		},
		[]models.InlineKeyboardButton{
			{Text: l.T("am.btn_link_desc"), CallbackData: "am:ld:" + link.ID},
			{Text: l.T("am.btn_slug"), CallbackData: "am:ls:" + link.ID},
		},
		flag(link.ShowMetadata, "am.flag_meta", "m"),
		flag(link.AllowDownload, "am.flag_download", "d"),
		flag(link.AllowUpload, "am.flag_upload", "u"),
		btn(l.T("am.btn_link_delete"), "am:ldel:"+link.ID),
		btn(l.T("am.btn_back"), "am:links:"+linkAlbumID(link, s.user.AlbumCtx)),
	))
}

func (t *Bot) handleLinkInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) {
	s, ok := t.inputSession(ctx, msg, user, pending)
	if !ok {
		return
	}
	l := s.l
	text := strings.TrimSpace(msg.Text)
	// the password must not stay in the chat history
	t.deleteInputMessage(ctx, msg)

	if user.LinkCtx == "" {
		t.clearPending(ctx, user.TgID)
		t.sendText(ctx, msg.Chat.ID, l.T("am.stale"))
		return
	}
	link, err := s.c.SharedLink(ctx, user.LinkCtx)
	if err != nil {
		t.clearPending(ctx, user.TgID)
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_to_list"), "am:list:0")))
		return
	}
	retry := kb(btn(l.T("am.btn_cancel"), "am:l:"+link.ID))
	if text == "" {
		s.show(l.T("am.empty_link_text"), retry)
		return
	}

	var password *string
	switch pending.Kind {
	case db.PendingLinkExpiry:
		dur, ok := parseDuration(text)
		if !ok {
			s.show(l.T("am.bad_expiry"), retry)
			return
		}
		at := time.Now().Add(dur)
		link.ExpiresAt = &at
	case db.PendingLinkPassword:
		password = &text
	case db.PendingLinkDesc:
		link.Description = &text
	case db.PendingLinkSlug:
		if !slugRe.MatchString(text) {
			s.show(l.T("am.bad_slug"), retry)
			return
		}
		link.Slug = &text
	}

	saved, err := s.c.UpdateSharedLink(ctx, link, password)
	if errors.Is(err, immich.ErrSlugTaken) {
		s.show(l.T("am.slug_taken"), retry)
		return
	}
	t.clearPending(ctx, user.TgID)
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:l:"+link.ID)))
		return
	}
	t.amLink(ctx, s, saved, "")
}
