package telegram

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/namematch"
)

const (
	faceTTL        = 20 * time.Minute
	facePageSize   = 6
	faceMaxName    = 100
	faceMaxQuery   = 60
	faceAssetsPage = 250
	faceMergeWarn  = 30
)

type faceMode int

const (
	faceModeMenu faceMode = iota
	faceModeCard
	faceModeList
	faceModeBirth
	faceModeBirthText
	faceModePick
	faceModeCheck
	faceModeDup
	faceModeName
	faceModeConfirm
	faceModeHide
)

const (
	kindQueue  = 'q'
	kindNamed  = 'n'
	kindHidden = 'h'
)

const (
	faceViewOne = 1
	faceView6   = 6
	faceView4   = 4
)

type faceBirth struct {
	stage, decade, year, month int
}

type faceSession struct {
	mu        sync.Mutex
	expiresAt atomic.Int64

	l       *i18n.Locale
	c       *immich.Client
	uid     int64
	chatID  int64
	msgID   int
	isPhoto bool
	mode    faceMode
	notice  string
	gen     int
	// the photo on screen is the card frame, not a sheet or a collage
	cardPhoto bool

	people []immich.Person
	counts map[string]int
	thumbs map[string]image.Image

	kind  byte
	all   []immich.Person
	list  []immich.Person
	pos   int
	page  int
	query string

	card *faceCard

	pickAll   []immich.Person
	pick      []immich.Person
	pickPage  int
	pickQuery string

	target      immich.Person
	targetTiles []image.Image
	targetTotal int
	shown       map[string]bool
	// the check screen comes back as it was when the final confirmation is declined
	checkText string
	checkKB   *models.InlineKeyboardMarkup

	pendingName string
	dups        []immich.Person

	bd faceBirth
}

type faceCard struct {
	p      immich.Person
	total  int
	assets []immich.PersonAsset
	cursor string
	// -1 is the current cover from immich, the api does not say which photo it is
	idx   int
	cover string
	// coverJPEG is the cover frame, after a change it is our own crop, immich renders its thumbnail later
	coverJPEG []byte
	coverImg  image.Image
	crops     map[string]image.Image

	// one photo at a time or a grid of 6 / 4, page is a grid page
	view int
	page int
}

type faceScreen struct {
	text  string
	photo []byte
	keep  bool
	card  bool
	kb    *models.InlineKeyboardMarkup
}

func (s *faceSession) touch() {
	s.expiresAt.Store(time.Now().Add(faceTTL).UnixNano())
}

func (s *faceSession) expired() bool {
	return time.Now().UnixNano() > s.expiresAt.Load()
}

func (t *Bot) faceGet(userID int64) *faceSession {
	t.faceMu.Lock()
	defer t.faceMu.Unlock()
	s := t.faceSessions[userID]
	if s == nil {
		return nil
	}
	if s.expired() {
		delete(t.faceSessions, userID)
		return nil
	}
	return s
}

// returns the session locked, a click and a typed name of one user never run in parallel
func (t *Bot) faceLock(user db.User) *faceSession {
	s := t.faceGet(user.TgID)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if t.faceGet(user.TgID) != s {
		s.mu.Unlock()
		return nil
	}
	s.l = t.loc(user)
	s.touch()
	return s
}

func (t *Bot) faceUnregister(userID int64) *faceSession {
	t.faceMu.Lock()
	defer t.faceMu.Unlock()
	old := t.faceSessions[userID]
	delete(t.faceSessions, userID)
	for id, s := range t.faceSessions {
		if s.expired() {
			delete(t.faceSessions, id)
		}
	}
	return old
}

// must not be called with the session lock held
func (t *Bot) faceForget(ctx context.Context, userID int64) {
	old := t.faceUnregister(userID)
	if old == nil {
		return
	}
	old.mu.Lock()
	defer old.mu.Unlock()
	t.faceDelete(ctx, old)
}

func (t *Bot) handleFaceCommand(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendEphemeral(ctx, msg.Chat.ID, l.T("am.connect_immich"))
		return
	}

	t.faceForget(ctx, user.TgID)
	s := &faceSession{
		l:      l,
		c:      t.immich.WithKey(apiKey),
		uid:    user.TgID,
		chatID: msg.Chat.ID,
		counts: make(map[string]int),
		thumbs: make(map[string]image.Image),
	}
	s.touch()
	s.mu.Lock()
	defer s.mu.Unlock()

	t.faceMu.Lock()
	t.faceSessions[user.TgID] = s
	t.faceMu.Unlock()

	t.faceMenu(ctx, s)
}

const faceOpTimeout = 90 * time.Second

func (t *Bot) handleFaceCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, rest string, answer *string) {
	ctx, cancel := context.WithTimeout(ctx, faceOpTimeout)
	defer cancel()
	msg := cq.Message.Message
	s := t.faceLock(user)
	if s != nil {
		defer s.mu.Unlock()
	}
	if s == nil || msg == nil || msg.ID != s.msgID {
		*answer = t.loc(user).T("face.expired")
		t.closeCard(ctx, msg)
		return
	}

	action, arg, _ := strings.Cut(rest, ":")
	// destructive buttons carry the card generation, a queued double tap lands on the next person otherwise
	if base, g, ok := strings.Cut(action, "."); ok {
		if n, err := strconv.Atoi(g); err != nil || n != s.gen {
			return
		}
		action = base
	}
	switch action {
	case "z":
	case "c":
		t.faceUnregister(user.TgID)
		t.faceDelete(ctx, s)
	case "m":
		t.faceMenu(ctx, s)
	case "q":
		t.faceStartQueue(ctx, s, answer)
	case "n":
		t.faceStartCatalog(ctx, s, kindNamed, answer)
	case "h":
		t.faceStartCatalog(ctx, s, kindHidden, answer)
	case "l":
		s.page, _ = strconv.Atoi(arg)
		t.faceShowList(ctx, s)
	case "lx":
		s.query, s.page = "", 0
		t.faceShowList(ctx, s)
	case "o":
		t.faceOpenFromList(ctx, s, arg)
	case "sk":
		t.faceNext(ctx, s, false, answer)
	default:
		t.faceCardCallback(ctx, s, action, arg, answer)
	}
}

func (t *Bot) faceCardCallback(ctx context.Context, s *faceSession, action, arg string, answer *string) {
	if s.card == nil {
		return
	}
	switch action {
	case "pv":
		t.facePhoto(ctx, s, -1)
	case "nx":
		t.facePhoto(ctx, s, 1)
	case "v1":
		t.faceSetView(ctx, s, faceViewOne)
	case "v4":
		t.faceSetView(ctx, s, faceView4)
	case "v6":
		t.faceSetView(ctx, s, faceView6)
	case "vp":
		t.faceGridPage(ctx, s, false)
	case "vn":
		t.faceGridPage(ctx, s, true)
	case "cvi":
		i, err := strconv.Atoi(arg)
		if err == nil {
			t.faceSetCoverIndex(ctx, s, i, answer)
		}
	case "cv":
		t.faceSetCover(ctx, s, answer)
	case "nm":
		t.faceAskName(ctx, s)
	case "nmc":
		t.faceCaption(ctx, s)
	case "hd":
		t.faceAskHide(ctx, s)
	case "hdy":
		if s.mode == faceModeHide {
			t.faceSetHidden(ctx, s, true, answer)
		}
	case "hdn":
		if s.mode == faceModeHide {
			t.faceCaption(ctx, s)
		}
	case "uh":
		t.faceSetHidden(ctx, s, false, answer)
	case "dm", "dk", "dc":
		t.faceDupCallback(ctx, s, action, arg, answer)
	case "bd", "bdd", "bdy", "bdm", "bdx", "bdb", "bdc", "bdr", "bdt":
		t.faceBirthCallback(ctx, s, action, arg, answer)
	default:
		t.faceMergeCallback(ctx, s, action, arg, answer)
	}
}

func (t *Bot) handleFaceText(ctx context.Context, msg *models.Message, user db.User) bool {
	s := t.faceLock(user)
	if s == nil {
		return false
	}
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, faceOpTimeout)
	defer cancel()

	// other screens do not read text, leave it to the normal flow so uploads still work next to /face
	if !s.readsText() {
		return false
	}

	t.deleteInputMessage(ctx, msg)
	text := strings.TrimSpace(msg.Text)
	switch s.mode {
	case faceModeCard, faceModeName:
		t.faceApplyName(ctx, s, text)
	case faceModeList:
		s.query, s.page = truncateRunes(text, faceMaxQuery), 0
		t.faceShowList(ctx, s)
	case faceModePick:
		s.pickQuery, s.pickPage = truncateRunes(text, faceMaxQuery), 0
		t.facePickShow(ctx, s)
	case faceModeBirthText:
		t.faceBirthTyped(ctx, s, text)
	}
	return true
}

func (t *Bot) handleFaceContact(ctx context.Context, msg *models.Message, user db.User) {
	s := t.faceLock(user)
	if s == nil {
		return
	}
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, faceOpTimeout)
	defer cancel()

	if !s.takesName() || msg.Contact == nil {
		return
	}
	t.deleteInputMessage(ctx, msg)

	c := msg.Contact
	birth := false
	if c.UserID != 0 {
		if date, ok := t.contactBirthdate(ctx, c.UserID); ok {
			birth = t.faceSetBirth(ctx, s, date)
		}
	}
	if name := strings.TrimSpace(c.FirstName + " " + c.LastName); name != "" {
		t.faceApplyName(ctx, s, name)
		return
	}
	if birth {
		t.faceCaption(ctx, s)
	}
}

// tg gives a birthday only for users who already wrote to the bot and opened it in privacy settings
func (t *Bot) contactBirthdate(ctx context.Context, userID int64) (string, bool) {
	info, err := t.api.GetChat(ctx, &bot.GetChatParams{ChatID: userID})
	if err != nil {
		t.logger.Debug("get chat for birthdate failed", "err", err)
		return "", false
	}
	b := info.Birthdate
	if b.Day == 0 || b.Month == 0 || b.Year == 0 {
		return "", false
	}
	d := time.Date(b.Year, time.Month(b.Month), b.Day, 0, 0, 0, 0, time.UTC)
	if d.Day() != b.Day || d.After(time.Now()) {
		return "", false
	}
	return d.Format("2006-01-02"), true
}

type faceStats struct {
	total, named, unnamed, hidden int
}

func faceCount(people []immich.Person) faceStats {
	st := faceStats{total: len(people)}
	for _, p := range people {
		switch {
		case p.IsHidden:
			st.hidden++
		case p.Name == "":
			st.unnamed++
		default:
			st.named++
		}
	}
	return st
}

func faceSelect(people []immich.Person, keep func(immich.Person) bool) []immich.Person {
	var out []immich.Person
	for _, p := range people {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}

func faceUnnamed(people []immich.Person) []immich.Person {
	return faceSelect(people, func(p immich.Person) bool { return !p.IsHidden && p.Name == "" })
}

func faceNamed(people []immich.Person) []immich.Person {
	return faceSelect(people, func(p immich.Person) bool { return !p.IsHidden && p.Name != "" })
}

func faceHidden(people []immich.Person) []immich.Person {
	return faceSelect(people, func(p immich.Person) bool { return p.IsHidden })
}

func faceFilter(all []immich.Person, query string) []immich.Person {
	if strings.TrimSpace(query) == "" {
		return all
	}
	names := make([]string, len(all))
	for i, p := range all {
		names[i] = p.Name
	}
	hits := namematch.Search(query, names)
	out := make([]immich.Person, 0, len(hits))
	for _, h := range hits {
		out = append(out, all[h.Index])
	}
	return out
}

func (t *Bot) faceMenu(ctx context.Context, s *faceSession) {
	s.mode = faceModeMenu
	s.card = nil
	people, err := s.c.People(ctx)
	if err != nil {
		t.logger.Warn("face people failed", "err", err)
		t.faceRender(ctx, s, faceScreen{text: s.l.T("face.load_failed"), kb: kb(btn(s.l.T("common.btn_close"), "f:c"))})
		return
	}
	s.people = people

	st := faceCount(people)
	percent := 0
	if seen := st.named + st.unnamed; seen > 0 {
		percent = st.named * 100 / seen
	}
	text := s.l.T("face.menu", st.total, st.named, percent, st.unnamed, st.hidden)
	markup := kb(
		btn(s.l.T("face.btn_queue", st.unnamed), "f:q"),
		btn(s.l.T("face.btn_named", st.named), "f:n"),
		btn(s.l.T("face.btn_hidden", st.hidden), "f:h"),
		btn(s.l.T("common.btn_close"), "f:c"),
	)
	t.faceRender(ctx, s, faceScreen{text: text, kb: markup})
}

// puts people never shown first in random order, then the rest from the longest unseen
func faceRandomOrder(list []immich.Person, seen map[string]int64) []immich.Person {
	out := slices.Clone(list)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	slices.SortStableFunc(out, func(a, b immich.Person) int {
		return cmp.Compare(seen[a.ID], seen[b.ID])
	})
	return out
}

func (t *Bot) faceShuffled(ctx context.Context, s *faceSession, list []immich.Person) []immich.Person {
	seen, err := t.db.FaceSeen(ctx, s.uid)
	if err != nil {
		t.logger.Warn("face seen failed", "err", err)
	}
	return faceRandomOrder(list, seen)
}

func (t *Bot) faceMarkSeen(ctx context.Context, s *faceSession, people []immich.Person) {
	ids := make([]string, len(people))
	for i, p := range people {
		ids[i] = p.ID
	}
	if err := t.db.MarkFaceSeen(ctx, s.uid, ids, time.Now().UnixNano()); err != nil {
		t.logger.Warn("face mark seen failed", "err", err)
	}
}

func (t *Bot) faceStartQueue(ctx context.Context, s *faceSession, answer *string) {
	list := faceUnnamed(s.people)
	if len(list) == 0 {
		*answer = s.l.T("face.empty_queue")
		return
	}
	list = t.faceShuffled(ctx, s, list)
	s.kind, s.list, s.pos = kindQueue, list, 0
	t.faceOpenCard(ctx, s, list[0])
}

func (t *Bot) faceStartCatalog(ctx context.Context, s *faceSession, kind byte, answer *string) {
	all := faceNamed(s.people)
	if kind == kindHidden {
		all = t.faceShuffled(ctx, s, faceHidden(s.people))
	}
	if len(all) == 0 {
		*answer = s.l.T("face.empty_list")
		return
	}
	s.kind, s.all, s.query, s.page = kind, all, "", 0
	t.faceShowList(ctx, s)
}

// a named person is renamed only from the "change name" screen, an unnamed one takes a name right on the card
func (s *faceSession) takesName() bool {
	if s.card == nil {
		return false
	}
	return s.mode == faceModeName || (s.mode == faceModeCard && s.card.p.Name == "")
}

func (s *faceSession) readsText() bool {
	switch s.mode {
	case faceModeList, faceModePick, faceModeBirthText:
		return true
	}
	return s.takesName()
}

func (t *Bot) faceFillCounts(ctx context.Context, s *faceSession, people []immich.Person) {
	var missing []immich.Person
	for _, p := range people {
		if _, ok := s.counts[p.ID]; !ok {
			missing = append(missing, p)
		}
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range missing {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.c.PersonAssetCount(ctx, p.ID)
			if err != nil {
				return
			}
			mu.Lock()
			s.counts[p.ID] = n
			mu.Unlock()
		}()
	}
	wg.Wait()
}

func faceSlice(list []immich.Person, page int) (items []immich.Person, from, pages int) {
	pages = max(1, (len(list)+facePageSize-1)/facePageSize)
	from = min(max(page, 0), pages-1) * facePageSize
	return list[from:min(from+facePageSize, len(list))], from, pages
}

func facePager(l *i18n.Locale, page, pages int, prefix string) []models.InlineKeyboardButton {
	prev, next := (page+pages-1)%pages, (page+1)%pages
	return []models.InlineKeyboardButton{
		{Text: l.T("face.btn_prev"), CallbackData: fmt.Sprintf("%s:%d", prefix, prev)},
		{Text: fmt.Sprintf("%d / %d", page+1, pages), CallbackData: "f:z"},
		{Text: l.T("face.btn_next"), CallbackData: fmt.Sprintf("%s:%d", prefix, next)},
	}
}

func (t *Bot) faceShowList(ctx context.Context, s *faceSession) {
	s.mode = faceModeList
	s.card = nil
	s.list = faceFilter(s.all, s.query)

	items, from, pages := faceSlice(s.list, s.page)
	s.page = from / facePageSize
	photo, rows := t.faceSheet(ctx, s, items, from, "o")
	if s.kind == kindHidden && s.query == "" {
		t.faceMarkSeen(ctx, s, items)
	}

	title := "face.list_named"
	if s.kind == kindHidden {
		title = "face.list_hidden"
	}
	var b strings.Builder
	b.WriteString(s.l.T(title, len(s.all)))
	b.WriteString("\n")
	switch {
	case s.query != "":
		b.WriteString(s.l.T("face.list_search", esc(s.query), len(s.list)))
	default:
		b.WriteString(s.l.T("face.list_hint", s.page+1, pages))
	}

	if pages > 1 {
		rows = append(rows, facePager(s.l, s.page, pages, "f:l"))
	}
	if s.query != "" {
		rows = append(rows, btn(s.l.T("face.btn_search_clear"), "f:lx"))
	}
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: s.l.T("face.btn_back"), CallbackData: "f:m"},
		{Text: s.l.T("common.btn_close"), CallbackData: "f:c"},
	})
	t.faceRender(ctx, s, faceScreen{text: b.String(), photo: photo, kb: kb(rows...), keep: photo == nil})
}

func (t *Bot) faceOpenFromList(ctx context.Context, s *faceSession, arg string) {
	i, err := strconv.Atoi(arg)
	if err != nil || i < 0 || i >= len(s.list) {
		return
	}
	s.pos = i
	t.faceOpenCard(ctx, s, s.list[i])
}

// moves on after a person left the queue (removed) or was skipped
func (t *Bot) faceNext(ctx context.Context, s *faceSession, removed bool, answer *string) {
	if s.kind != kindQueue {
		t.faceShowList(ctx, s)
		return
	}
	if !removed {
		s.pos++
	}
	if s.pos >= len(s.list) {
		if *answer == "" {
			*answer = s.l.T("face.queue_done")
		}
		t.faceMenu(ctx, s)
		return
	}
	t.faceOpenCard(ctx, s, s.list[s.pos])
}

func replaceByID(list []immich.Person, p immich.Person) {
	for i := range list {
		if list[i].ID == p.ID {
			list[i] = p
		}
	}
}

// a fresh slice: s.list may share its array with s.all
func dropByID(list []immich.Person, id string) []immich.Person {
	out := make([]immich.Person, 0, len(list))
	for _, p := range list {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return out
}

func (s *faceSession) patchPerson(p immich.Person) {
	for _, list := range [][]immich.Person{s.people, s.all, s.list, s.pickAll, s.pick} {
		replaceByID(list, p)
	}
}

// removes the person from every list, people included when it is gone for good
func (s *faceSession) dropPerson(id string, gone bool) {
	s.all = dropByID(s.all, id)
	s.list = dropByID(s.list, id)
	s.pickAll = dropByID(s.pickAll, id)
	s.pick = dropByID(s.pick, id)
	if gone {
		s.people = dropByID(s.people, id)
	}
}

func notModified(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not modified")
}

func (t *Bot) faceDelete(ctx context.Context, s *faceSession) {
	if s.msgID == 0 {
		return
	}
	t.closeCard(ctx, &models.Message{ID: s.msgID, Chat: models.Chat{ID: s.chatID}})
	s.msgID, s.isPhoto, s.cardPhoto = 0, false, false
}

// puts a close button at the bottom of every face screen that does not have one yet
func faceWithClose(l *i18n.Locale, markup *models.InlineKeyboardMarkup) *models.InlineKeyboardMarkup {
	if markup == nil {
		markup = &models.InlineKeyboardMarkup{}
	}
	for _, row := range markup.InlineKeyboard {
		for _, b := range row {
			if b.CallbackData == "f:c" {
				return markup
			}
		}
	}
	rows := slices.Clone(markup.InlineKeyboard)
	rows = append(rows, []models.InlineKeyboardButton{{Text: l.T("common.btn_close"), CallbackData: "f:c"}})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (t *Bot) faceRender(ctx context.Context, s *faceSession, scr faceScreen) {
	scr.kb = faceWithClose(s.l, scr.kb)
	switch {
	case scr.photo != nil:
		t.faceRenderPhoto(ctx, s, scr)
	case scr.keep && s.isPhoto:
		t.faceEditCaption(ctx, s, scr)
	default:
		t.faceRenderText(ctx, s, scr)
	}
}

func (t *Bot) faceRenderPhoto(ctx context.Context, s *faceSession, scr faceScreen) {
	if s.msgID != 0 {
		_, err := t.api.EditMessageMedia(ctx, &bot.EditMessageMediaParams{
			ChatID:    s.chatID,
			MessageID: s.msgID,
			Media: &models.InputMediaPhoto{
				Media:           "attach://face.jpg",
				MediaAttachment: bytes.NewReader(scr.photo),
				Caption:         scr.text,
				ParseMode:       models.ParseModeHTML,
			},
			ReplyMarkup: scr.kb,
		})
		if err == nil || notModified(err) {
			s.isPhoto, s.cardPhoto = true, scr.card
			return
		}
		t.logger.Debug("face edit media failed", "err", err)
		t.faceDelete(ctx, s)
	}

	m, err := t.api.SendPhoto(ctx, &bot.SendPhotoParams{
		ChatID:      s.chatID,
		Photo:       &models.InputFileUpload{Filename: "face.jpg", Data: bytes.NewReader(scr.photo)},
		Caption:     scr.text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: scr.kb,
	})
	if err != nil {
		t.logger.Warn("face send photo failed", "err", err)
		return
	}
	s.msgID, s.isPhoto, s.cardPhoto = m.ID, true, scr.card
}

func (t *Bot) faceEditCaption(ctx context.Context, s *faceSession, scr faceScreen) {
	_, err := t.api.EditMessageCaption(ctx, &bot.EditMessageCaptionParams{
		ChatID:      s.chatID,
		MessageID:   s.msgID,
		Caption:     scr.text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: scr.kb,
	})
	if err != nil && !notModified(err) {
		// the photo may be gone, draw the screen as a new message
		t.logger.Debug("face edit caption failed", "err", err)
		t.faceRenderText(ctx, s, scr)
	}
}

func (t *Bot) runFaceJanitor(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		t.faceMu.Lock()
		for id, s := range t.faceSessions {
			if s.expired() {
				delete(t.faceSessions, id)
			}
		}
		t.faceMu.Unlock()
	}
}

func (t *Bot) faceRenderText(ctx context.Context, s *faceSession, scr faceScreen) {
	// tg cannot turn a photo message back into text
	if s.isPhoto {
		t.faceDelete(ctx, s)
	}
	if s.msgID != 0 {
		_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:             s.chatID,
			MessageID:          s.msgID,
			Text:               scr.text,
			ParseMode:          models.ParseModeHTML,
			ReplyMarkup:        scr.kb,
			LinkPreviewOptions: noLinkPreview(),
		})
		if err == nil || notModified(err) {
			return
		}
		t.logger.Debug("face edit text failed", "err", err)
		t.faceDelete(ctx, s)
	}

	if m := t.sendMarkup(ctx, s.chatID, scr.text, scr.kb); m != nil {
		s.msgID, s.isPhoto = m.ID, false
	}
}
