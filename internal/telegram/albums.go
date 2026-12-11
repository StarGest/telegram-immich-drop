package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

// one screen of the album manager goes either into the pressed message or into the input prompt
type amSession struct {
	user db.User
	l    *i18n.Locale
	c    *immich.Client
	show func(text string, kb *models.InlineKeyboardMarkup)
}

func btn(text, data string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{{Text: text, CallbackData: data}}
}

func kb(rows ...[]models.InlineKeyboardButton) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// two uuids do not fit into 64 bytes of callback data, so member buttons carry
// the album id head and the full id comes from users.album_ctx
func idHead(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func (t *Bot) handleAlbumsCommand(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("am.connect_immich"))
		return
	}
	s := &amSession{user: user, l: l, c: t.immich.WithKey(apiKey)}
	s.show = func(text string, markup *models.InlineKeyboardMarkup) {
		t.sendMarkup(ctx, msg.Chat.ID, text, markup)
	}
	t.amList(ctx, s, 0, "")
}

func (t *Bot) handleAlbumManagerCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, rest string) {
	l := t.loc(user)
	// any button drops a half typed name or password
	t.clearPending(ctx, user.TgID)

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("am.connect_immich"), nil)
		return
	}
	s := &amSession{user: user, l: l, c: t.immich.WithKey(apiKey)}
	s.show = func(text string, markup *models.InlineKeyboardMarkup) {
		t.editMessage(ctx, cq, text, markup)
	}

	action, arg, _ := strings.Cut(rest, ":")
	switch action {
	case "list":
		page, _ := strconv.Atoi(arg)
		t.amList(ctx, s, page, "")
	case "new":
		t.amAsk(ctx, cq, user, db.PendingAlbumNew, l.T("am.ask_name"), kb(btn(l.T("am.btn_cancel"), "am:list:0")))
	case "o":
		t.amAlbum(ctx, s, arg, "")
	case "n":
		s.show = func(text string, markup *models.InlineKeyboardMarkup) {
			t.sendMarkup(ctx, t.chatIDOf(cq), text, markup)
		}
		t.amAlbum(ctx, s, arg, "")
	case "ren":
		album, ok := t.amOwned(ctx, s, arg)
		if !ok {
			return
		}
		t.setAlbumCtx(ctx, user, album.ID)
		t.amAsk(ctx, cq, user, db.PendingAlbumRename, l.T("am.ask_rename", esc(album.AlbumName)),
			kb(btn(l.T("am.btn_cancel"), "am:o:"+album.ID)))
	case "desc":
		album, ok := t.amOwned(ctx, s, arg)
		if !ok {
			return
		}
		t.setAlbumCtx(ctx, user, album.ID)
		rows := [][]models.InlineKeyboardButton{}
		if album.Description != "" {
			rows = append(rows, btn(l.T("am.btn_desc_clear"), "am:descclr:"+album.ID))
		}
		rows = append(rows, btn(l.T("am.btn_cancel"), "am:o:"+album.ID))
		t.amAsk(ctx, cq, user, db.PendingAlbumDesc, l.T("am.ask_desc", esc(album.AlbumName)), kb(rows...))
	case "descclr":
		empty := ""
		if err := s.c.UpdateAlbum(ctx, arg, nil, &empty); err != nil {
			s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:o:"+arg)))
			return
		}
		t.amAlbum(ctx, s, arg, "")
	case "del":
		album, ok := t.amOwned(ctx, s, arg)
		if !ok {
			return
		}
		s.show(l.T("am.delete_ask", esc(album.AlbumName)), kb(
			btn(l.T("am.btn_delete_yes"), "am:dely:"+album.ID),
			btn(l.T("am.btn_back"), "am:o:"+album.ID),
		))
	case "dely":
		t.amDelete(ctx, s, arg)
	case "users":
		t.amUsers(ctx, s, arg, "")
	case "add":
		t.amAddPick(ctx, s, arg)
	case "ua", "u", "urm", "urmy", "urv", "ure":
		t.amMemberAction(ctx, s, action, arg)
	default:
		t.handleLinkCallback(ctx, s, cq, action, arg)
	}
}

func (t *Bot) amAsk(ctx context.Context, cq *models.CallbackQuery, user db.User, kind, text string, markup *models.InlineKeyboardMarkup) {
	t.editMessage(ctx, cq, text, markup)
	pending := db.PendingInput{TgID: user.TgID, Kind: kind, ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix()}
	if msg := cq.Message.Message; msg != nil {
		id := int64(msg.ID)
		pending.PromptMessageID = &id
	}
	if err := t.db.SetPendingInput(ctx, pending); err != nil {
		t.logger.Error("set pending input failed", "tg_id", user.TgID, "err", err)
	}
}

func (t *Bot) setAlbumCtx(ctx context.Context, user db.User, albumID string) {
	if err := t.db.SetAlbumCtx(ctx, user.TgID, albumID); err != nil {
		t.logger.Warn("set album ctx failed", "tg_id", user.TgID, "err", err)
	}
}

func (t *Bot) amErr(l *i18n.Locale, err error) string {
	t.logger.Warn("album manager", "err", err)
	if errors.Is(err, immich.ErrUnauthorized) {
		return l.T("am.denied", esc(err.Error()))
	}
	return l.T("am.failed", esc(err.Error()))
}

// keys saved before the album manager have no immich user id yet
func (t *Bot) myImmichID(ctx context.Context, s *amSession) string {
	if s.user.ImmichUserID != "" {
		return s.user.ImmichUserID
	}
	info, err := s.c.ValidateKey(ctx)
	if err != nil || info.ID == "" {
		return ""
	}
	if err := t.db.SetImmichUserID(ctx, s.user.TgID, info.ID); err != nil {
		t.logger.Warn("save immich user id failed", "tg_id", s.user.TgID, "err", err)
	}
	s.user.ImmichUserID = info.ID
	return info.ID
}

func (t *Bot) isOwner(ctx context.Context, s *amSession, album immich.Album) bool {
	owner, ok := album.Owner()
	return ok && owner.ID != "" && owner.ID == t.myImmichID(ctx, s)
}

func (t *Bot) amOwned(ctx context.Context, s *amSession, albumID string) (immich.Album, bool) {
	album, err := s.c.GetAlbum(ctx, albumID)
	if err != nil {
		s.show(t.amErr(s.l, err), kb(btn(s.l.T("am.btn_to_list"), "am:list:0")))
		return immich.Album{}, false
	}
	if !t.isOwner(ctx, s, album) {
		t.amAlbum(ctx, s, albumID, "")
		return immich.Album{}, false
	}
	return album, true
}

func roleText(l *i18n.Locale, role string) string {
	switch role {
	case immich.RoleOwner:
		return l.T("am.role_owner")
	case immich.RoleEditor:
		return l.T("am.role_editor")
	default:
		return l.T("am.role_viewer")
	}
}

func (t *Bot) amList(ctx context.Context, s *amSession, page int, prefix string) {
	l := s.l
	albums, err := s.c.ListAlbums(ctx)
	if err != nil {
		s.show(t.amErr(l, err), nil)
		return
	}
	me := t.myImmichID(ctx, s)

	perPage := max(1, t.cfg.AlbumPageSize)
	pages := max(1, (len(albums)+perPage-1)/perPage)
	page = min(max(page, 0), pages-1)
	end := min(len(albums), (page+1)*perPage)

	rows := [][]models.InlineKeyboardButton{btn(l.T("am.btn_new"), "am:new")}
	for _, a := range albums[page*perPage : end] {
		name := truncateRunes(a.AlbumName, 28)
		if owner, ok := a.Owner(); ok && owner.ID != me {
			name = "👥 " + name
		}
		rows = append(rows, btn(name, "am:o:"+a.ID))
	}
	if pages > 1 {
		nav := []models.InlineKeyboardButton{}
		if page > 0 {
			nav = append(nav, models.InlineKeyboardButton{Text: "⬅️", CallbackData: fmt.Sprintf("am:list:%d", page-1)})
		}
		nav = append(nav, models.InlineKeyboardButton{Text: fmt.Sprintf("%d/%d", page+1, pages), CallbackData: fmt.Sprintf("am:list:%d", page)})
		if page < pages-1 {
			nav = append(nav, models.InlineKeyboardButton{Text: "➡️", CallbackData: fmt.Sprintf("am:list:%d", page+1)})
		}
		rows = append(rows, nav)
	}
	rows = append(rows, btn(l.T("am.btn_settings"), "set:back"))
	rows = append(rows, closeRow(l))

	text := l.T("am.list")
	if len(albums) == 0 {
		text = l.T("am.list_empty")
	}
	s.show(prefix+text, kb(rows...))
}

func (t *Bot) amAlbum(ctx context.Context, s *amSession, albumID, prefix string) {
	l := s.l
	album, err := s.c.GetAlbum(ctx, albumID)
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_to_list"), "am:list:0")))
		return
	}
	t.setAlbumCtx(ctx, s.user, album.ID)
	owner := t.isOwner(ctx, s, album)

	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(l.T("am.title", esc(album.AlbumName)))
	b.WriteString("\n<blockquote>")
	if album.Description != "" {
		b.WriteString(l.T("am.desc_line", esc(album.Description)))
	}
	b.WriteString(l.T("am.assets_line", album.AssetCount))
	if owner {
		b.WriteString(l.T("am.owner_you"))
	} else if o, ok := album.Owner(); ok {
		b.WriteString(l.T("am.owner_line", esc(o.DisplayName())))
	}
	if members := album.Members(); len(members) > 0 {
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, esc(m.User.DisplayName())+" ("+roleText(l, m.Role)+")")
		}
		b.WriteString(l.T("am.members_line", strings.Join(names, ", ")))
	} else {
		b.WriteString(l.T("am.members_none"))
	}
	if owner {
		if links, err := s.c.AlbumLinks(ctx, album.ID); err == nil {
			b.WriteString(l.T("am.links_line", len(links)))
		}
	}
	b.WriteString("</blockquote>")
	if !owner {
		b.WriteString("\n\n" + l.T("am.not_owner"))
	}
	if link := immich.AlbumLink(t.cfg.ImmichPublicURL, album.ID); link != "" {
		// am.open_immich starts with \n, the owner branch has no trailing line yet
		if owner {
			b.WriteString("\n")
		}
		b.WriteString(l.T("am.open_immich", esc(link)))
	}

	rows := [][]models.InlineKeyboardButton{}
	if owner {
		rows = append(rows,
			[]models.InlineKeyboardButton{
				{Text: l.T("am.btn_rename"), CallbackData: "am:ren:" + album.ID},
				{Text: l.T("am.btn_desc"), CallbackData: "am:desc:" + album.ID},
			},
			[]models.InlineKeyboardButton{
				{Text: l.T("am.btn_users"), CallbackData: "am:users:" + album.ID},
				{Text: l.T("am.btn_links"), CallbackData: "am:links:" + album.ID},
			},
			btn(l.T("am.btn_delete"), "am:del:"+album.ID),
		)
	}
	rows = append(rows, btn(l.T("am.btn_to_list"), "am:list:0"))
	s.show(b.String(), kb(rows...))
}

func (t *Bot) amDelete(ctx context.Context, s *amSession, albumID string) {
	l := s.l
	album, ok := t.amOwned(ctx, s, albumID)
	if !ok {
		return
	}
	if err := s.c.DeleteAlbum(ctx, album.ID); err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:o:"+album.ID)))
		return
	}
	if err := t.db.ForgetAlbum(ctx, album.ID); err != nil {
		t.logger.Warn("forget album failed", "album_id", album.ID, "err", err)
	}
	t.logger.Info("album deleted", "tg_id", s.user.TgID, "album_id", album.ID)
	t.amList(ctx, s, 0, l.T("am.deleted", esc(album.AlbumName)))
}

func (t *Bot) amUsers(ctx context.Context, s *amSession, albumID, prefix string) {
	l := s.l
	album, ok := t.amOwned(ctx, s, albumID)
	if !ok {
		return
	}
	t.setAlbumCtx(ctx, s.user, album.ID)

	var list strings.Builder
	rows := [][]models.InlineKeyboardButton{}
	for _, m := range album.Members() {
		row := l.T("am.user_row", m.User.DisplayName(), roleText(l, m.Role))
		list.WriteString(esc(row) + "\n")
		rows = append(rows, btn(truncateRunes(row, 40), "am:u:"+idHead(album.ID)+":"+m.User.ID))
	}
	if len(rows) == 0 {
		list.WriteString(l.T("am.users_none"))
	}
	rows = append(rows,
		btn(l.T("am.btn_add_user"), "am:add:"+album.ID),
		btn(l.T("am.btn_back"), "am:o:"+album.ID),
	)
	s.show(prefix+l.T("am.users", esc(album.AlbumName), list.String()), kb(rows...))
}

func (t *Bot) amAddPick(ctx context.Context, s *amSession, albumID string) {
	l := s.l
	album, ok := t.amOwned(ctx, s, albumID)
	if !ok {
		return
	}
	t.setAlbumCtx(ctx, s.user, album.ID)
	users, err := s.c.ListUsers(ctx)
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:users:"+album.ID)))
		return
	}

	inAlbum := map[string]bool{}
	for _, u := range album.AlbumUsers {
		inAlbum[u.User.ID] = true
	}
	rows := [][]models.InlineKeyboardButton{}
	for _, u := range users {
		if inAlbum[u.ID] || len(rows) >= 50 {
			continue
		}
		// only the name: email stays private between immich users
		rows = append(rows, btn(truncateRunes(u.Name, 40), "am:ua:"+idHead(album.ID)+":"+u.ID))
	}
	text := l.T("am.add_pick", esc(album.AlbumName))
	if len(rows) == 0 {
		text = l.T("am.add_none")
	}
	rows = append(rows, btn(l.T("am.btn_back"), "am:users:"+album.ID))
	s.show(text, kb(rows...))
}

func (t *Bot) amMemberAction(ctx context.Context, s *amSession, action, arg string) {
	l := s.l
	head, userID, ok := strings.Cut(arg, ":")
	albumID := s.user.AlbumCtx
	if !ok || userID == "" || albumID == "" || idHead(albumID) != head {
		s.show(l.T("am.stale"), nil)
		return
	}
	album, owned := t.amOwned(ctx, s, albumID)
	if !owned {
		return
	}

	if action == "ua" {
		name := userID
		if users, err := s.c.ListUsers(ctx); err == nil {
			for _, u := range users {
				if u.ID == userID {
					name = u.Name
				}
			}
		}
		if err := s.c.AddAlbumUser(ctx, album.ID, userID, immich.RoleViewer); err != nil {
			s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:users:"+album.ID)))
			return
		}
		t.amUsers(ctx, s, album.ID, l.T("am.user_added", esc(name)))
		return
	}

	var member immich.AlbumUser
	for _, m := range album.Members() {
		if m.User.ID == userID {
			member = m
		}
	}
	if member.User.ID == "" {
		t.amUsers(ctx, s, album.ID, "")
		return
	}
	name := member.User.DisplayName()
	back := btn(l.T("am.btn_back"), "am:users:"+album.ID)
	ref := idHead(album.ID) + ":" + userID

	switch action {
	case "urv", "ure":
		role := immich.RoleViewer
		if action == "ure" {
			role = immich.RoleEditor
		}
		if role != member.Role {
			if err := s.c.SetAlbumUserRole(ctx, album.ID, userID, role); err != nil {
				s.show(t.amErr(l, err), kb(back))
				return
			}
			member.Role = role
		}
	case "urm":
		s.show(l.T("am.remove_ask", esc(name), esc(album.AlbumName)), kb(
			btn(l.T("am.btn_remove_yes"), "am:urmy:"+ref),
			btn(l.T("am.btn_back"), "am:u:"+ref),
		))
		return
	case "urmy":
		if err := s.c.RemoveAlbumUser(ctx, album.ID, userID); err != nil {
			s.show(t.amErr(l, err), kb(back))
			return
		}
		t.amUsers(ctx, s, album.ID, l.T("am.user_removed", esc(name)))
		return
	}

	mark := func(role, label string) string {
		if member.Role == role {
			return "✅ " + label
		}
		return label
	}
	s.show(l.T("am.user", esc(name), roleText(l, member.Role)), kb(
		[]models.InlineKeyboardButton{
			{Text: mark(immich.RoleViewer, l.T("am.btn_role_viewer")), CallbackData: "am:urv:" + ref},
			{Text: mark(immich.RoleEditor, l.T("am.btn_role_editor")), CallbackData: "am:ure:" + ref},
		},
		btn(l.T("am.btn_remove_user"), "am:urm:"+ref),
		back,
	))
}

// the prompt message turns into the next screen, the typed text is removed to keep the chat clean
func (t *Bot) inputSession(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) (*amSession, bool) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.clearPending(ctx, user.TgID)
		t.sendText(ctx, msg.Chat.ID, l.T("am.connect_immich"))
		return nil, false
	}
	s := &amSession{user: user, l: l, c: t.immich.WithKey(apiKey)}
	s.show = func(text string, markup *models.InlineKeyboardMarkup) {
		if pending.PromptMessageID != nil {
			_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
				ChatID:             msg.Chat.ID,
				MessageID:          int(*pending.PromptMessageID),
				Text:               text,
				ParseMode:          models.ParseModeHTML,
				ReplyMarkup:        markup,
				LinkPreviewOptions: noLinkPreview(),
			})
			if err == nil {
				return
			}
			t.logger.Debug("edit prompt failed", "err", err)
		}
		t.sendMarkup(ctx, msg.Chat.ID, text, markup)
	}
	return s, true
}

func (t *Bot) handleAlbumPendingInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) bool {
	switch pending.Kind {
	case db.PendingAlbumNew, db.PendingAlbumFirstDesc, db.PendingAlbumRename, db.PendingAlbumDesc:
	case db.PendingLinkDesc, db.PendingLinkPassword, db.PendingLinkSlug, db.PendingLinkExpiry:
		t.handleLinkInput(ctx, msg, user, pending)
		return true
	default:
		return false
	}

	s, ok := t.inputSession(ctx, msg, user, pending)
	if !ok {
		return true
	}
	l := s.l
	text := strings.TrimSpace(msg.Text)
	t.deleteInputMessage(ctx, msg)
	if text == "" {
		t.sendText(ctx, msg.Chat.ID, l.T("am.empty_text"))
		return true
	}

	if pending.Kind == db.PendingAlbumNew {
		album, err := s.c.CreateAlbum(ctx, text, "", nil)
		if err != nil {
			t.clearPending(ctx, user.TgID)
			s.show(t.amErr(l, err), kb(btn(l.T("am.btn_to_list"), "am:list:0")))
			return true
		}
		t.setAlbumCtx(ctx, user, album.ID)
		pending.Kind = db.PendingAlbumFirstDesc
		pending.ExpiresAt = time.Now().Add(db.PendingInputTTL).Unix()
		if err := t.db.SetPendingInput(ctx, pending); err != nil {
			t.logger.Error("set pending input failed", "tg_id", user.TgID, "err", err)
		}
		s.show(l.T("am.ask_first_desc", esc(album.AlbumName)), kb(btn(l.T("am.btn_skip_desc"), "am:o:"+album.ID)))
		return true
	}

	t.clearPending(ctx, user.TgID)
	albumID := user.AlbumCtx
	if albumID == "" {
		t.sendText(ctx, msg.Chat.ID, l.T("am.stale"))
		return true
	}
	var err error
	if pending.Kind == db.PendingAlbumRename {
		err = s.c.UpdateAlbum(ctx, albumID, &text, nil)
	} else {
		err = s.c.UpdateAlbum(ctx, albumID, nil, &text)
	}
	if err != nil {
		s.show(t.amErr(l, err), kb(btn(l.T("am.btn_back"), "am:o:"+albumID)))
		return true
	}
	if pending.Kind == db.PendingAlbumRename {
		if err := t.db.RenameAlbum(ctx, albumID, text); err != nil {
			t.logger.Warn("rename album in db failed", "album_id", albumID, "err", err)
		}
	}
	t.amAlbum(ctx, s, albumID, "")
	return true
}
