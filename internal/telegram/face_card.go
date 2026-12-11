package telegram

import (
	"context"
	"fmt"
	"image"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/faces"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/namematch"
)

func (t *Bot) faceOpenCard(ctx context.Context, s *faceSession, p immich.Person) {
	s.mode = faceModeCard
	s.notice = ""
	s.gen++
	card := &faceCard{p: p, crops: make(map[string]image.Image), view: faceView4}
	// immich keeps the cover asset id to itself, only what the bot set survives a session
	if id, ok, err := t.db.FaceCover(ctx, p.ID); err != nil {
		t.logger.Warn("face cover read failed", "err", err)
	} else if ok {
		card.cover = id
	}
	s.card = card
	if s.kind == kindQueue {
		t.faceMarkSeen(ctx, s, []immich.Person{p})
	}

	if img, err := s.c.PersonThumbnail(ctx, p.ID); err == nil {
		cover := faces.CoverMark(faces.Fit(img, faceCardSide), 10)
		if data, err := encodeFace(cover); err == nil {
			card.coverJPEG, card.coverImg, card.idx = data, cover, -1
		}
	} else {
		t.logger.Debug("face cover thumbnail failed", "err", err)
	}

	assets, cursor, err := s.c.PersonAssets(ctx, p.ID, "", faceAssetsPage)
	if err != nil {
		t.logger.Warn("face assets failed", "err", err)
		s.notice = s.l.T("face.api_failed")
	}
	// a strict date order shows one day first, a random order keeps the user from naming a whole streak by mistake
	rand.Shuffle(len(assets), func(i, j int) { assets[i], assets[j] = assets[j], assets[i] })
	card.assets, card.cursor = assets, cursor
	if n, err := s.c.PersonAssetCount(ctx, p.ID); err == nil {
		card.total = n
	}
	card.total = max(card.total, len(assets))
	if cursor == "" {
		// statistics count videos too, the frames we can show are all loaded
		card.total = len(assets)
	}
	t.faceShowCard(ctx, s, 1)
}

// skips frames where no face can be cut out, step says which way to look for the next one
func (t *Bot) faceShowCard(ctx context.Context, s *faceSession, step int) {
	card := s.card
	if card.view > faceViewOne {
		t.faceShowGrid(ctx, s)
		return
	}
	n := len(card.assets)

	var photo []byte
	if card.idx < 0 {
		photo = card.coverJPEG
	}
	if photo == nil && card.idx < 0 && n > 0 {
		card.idx = 0
	}
	for range min(n, 8) {
		if photo != nil {
			break
		}
		a := card.assets[card.idx]
		data, err := t.faceCrop(ctx, s, a)
		if err == nil {
			photo = data
			break
		}
		t.logger.Debug("face crop failed", "asset", a.ID, "err", err)
		card.idx = (card.idx + step + n) % n
	}

	s.mode = faceModeCard
	t.faceRender(ctx, s, faceScreen{
		text:  t.faceCardText(s, photo != nil),
		photo: photo,
		card:  true,
		kb:    faceCardKeyboard(s),
	})
}

func gridCols(view int) int {
	if view == faceView4 {
		return 2
	}
	return 3
}

// the cover frame takes the first cell of the first page and a star instead of a number
func (c *faceCard) gridCover() bool {
	return c.coverImg != nil
}

func (c *faceCard) gridFirst() int {
	if c.gridCover() {
		return max(1, c.view-1)
	}
	return c.view
}

func (c *faceCard) gridPages() int {
	if n, first := len(c.assets), c.gridFirst(); n > first {
		return 1 + (n-first+c.view-1)/c.view
	}
	return 1
}

func (c *faceCard) gridOffset(page int) int {
	if !c.gridCover() || page == 0 {
		return page * c.view
	}
	return c.view - 1 + (page-1)*c.view
}

func (c *faceCard) gridCount(page int) int {
	if c.gridCover() && page == 0 {
		return c.gridFirst()
	}
	return c.view
}

// finds the page that holds a photo under the given page size
func (c *faceCard) pageOfView(idx, view int) int {
	idx = max(idx, 0)
	first := view
	if c.gridCover() {
		first = max(1, view-1)
		if idx < first {
			return 0
		}
		return 1 + (idx-first)/view
	}
	return idx / view
}

// makes sure the page holds photos, the next assets page loads on demand
func (t *Bot) faceGridStart(ctx context.Context, s *faceSession) int {
	card := s.card
	need := func() int {
		return card.gridOffset(card.page) + card.gridCount(card.page)
	}
	for card.cursor != "" && len(card.assets) < need() {
		more, next, err := s.c.PersonAssets(ctx, card.p.ID, card.cursor, faceAssetsPage)
		if err != nil {
			t.logger.Warn("face more assets failed", "err", err)
			s.notice = s.l.T("face.api_failed")
			break
		}
		if len(more) == 0 {
			break
		}
		rand.Shuffle(len(more), func(i, j int) { more[i], more[j] = more[j], more[i] })
		card.assets = append(card.assets, more...)
		card.cursor = next
		if next == "" {
			card.total = len(card.assets)
		}
	}
	card.page = min(max(card.page, 0), card.gridPages()-1)
	return card.gridOffset(card.page)
}

func (t *Bot) faceShowGrid(ctx context.Context, s *faceSession) {
	card := s.card
	start := t.faceGridStart(ctx, s)
	end := min(start+card.gridCount(card.page), len(card.assets))

	tiles := make([]image.Image, 0, end-start+1)
	labels := make([]int, 0, end-start+1)
	if card.gridCover() && card.page == 0 {
		tiles = append(tiles, card.coverImg)
		labels = append(labels, 0)
	}
	for i := start; i < end; i++ {
		a := card.assets[i]
		img, err := t.faceCropImage(ctx, s, a)
		if err != nil {
			t.logger.Debug("face grid crop failed", "asset", a.ID, "err", err)
			img = nil
		}
		tiles = append(tiles, img)
		// same numbers as the star buttons, the cover photo has no button and gets the star
		label := i - start + 1
		if a.ID == card.cover {
			label = 0
		}
		labels = append(labels, label)
	}

	var photo []byte
	if img := faces.Grid(tiles, gridCols(card.view), labels); img != nil {
		if data, err := encodeFace(img); err == nil {
			photo = data
		}
	}

	s.mode = faceModeCard
	t.faceRender(ctx, s, faceScreen{
		text:  t.faceCardText(s, photo != nil),
		photo: photo,
		card:  true,
		kb:    faceGridKeyboard(s),
	})
}

// switches the card between one photo and a grid, the first photo of the current page is kept
func (t *Bot) faceSetView(ctx context.Context, s *faceSession, view int) {
	card := s.card
	if card.view == view {
		return
	}
	first := card.gridOffset(card.page)
	switch {
	case card.view <= faceViewOne:
		card.page = card.pageOfView(card.idx, view)
	case view <= faceViewOne:
		if n := len(card.assets); n > 0 {
			card.idx = min(first, n-1)
		}
	default:
		card.page = card.pageOfView(first, view)
	}
	card.view = view
	if view <= faceViewOne {
		t.faceShowCard(ctx, s, 1)
		return
	}
	t.faceShowGrid(ctx, s)
}

func (t *Bot) faceGridPage(ctx context.Context, s *faceSession, forward bool) {
	card := s.card
	pages := card.gridPages()
	switch {
	case forward && card.page+1 >= pages && card.cursor != "":
		card.page++
	case forward:
		card.page = (card.page + 1) % pages
	default:
		card.page = (card.page - 1 + pages) % pages
	}
	t.faceShowGrid(ctx, s)
}

// sets the cover right from the grid, no extra tap on the single photo
func (t *Bot) faceSetCoverIndex(ctx context.Context, s *faceSession, idx int, answer *string) {
	card := s.card
	if idx < 0 || idx >= len(card.assets) {
		return
	}
	id := card.assets[idx].ID
	if card.cover == id {
		*answer = s.l.T("face.cover_already")
		return
	}
	if _, err := s.c.UpdatePerson(ctx, card.p.ID, immich.PersonPatch{FeatureFaceAssetID: &id}); err != nil {
		t.logger.Warn("face cover failed", "err", err)
		*answer = s.l.T("face.api_failed")
		return
	}
	t.faceApplyCover(ctx, s, idx)
	*answer = s.l.T("face.cover_set")
	t.faceShowGrid(ctx, s)
}

// the cover frame is redrawn from our crop, immich renders its own thumbnail later.
// the frame may appear or vanish, so the grid page is found again by its first photo
func (t *Bot) faceApplyCover(ctx context.Context, s *faceSession, idx int) {
	card := s.card
	first := card.gridOffset(card.page)
	card.cover = card.assets[idx].ID
	card.coverJPEG, card.coverImg = nil, nil
	if img, err := t.faceCropImage(ctx, s, card.assets[idx]); err == nil {
		cover := faces.CoverMark(faces.Fit(img, faceCardSide), 10)
		if data, err := encodeFace(cover); err == nil {
			card.coverJPEG, card.coverImg = data, cover
		}
	}
	if card.view > faceViewOne {
		card.page = card.pageOfView(first, card.view)
	}
	if err := t.db.SaveFaceCover(ctx, card.p.ID, card.cover); err != nil {
		t.logger.Warn("face cover save failed", "err", err)
	}
}

// keeps the cut out face, the grid renders the same pixels at a smaller size
func (t *Bot) faceCropImage(ctx context.Context, s *faceSession, a immich.PersonAsset) (image.Image, error) {
	card := s.card
	if img, ok := card.crops[a.ID]; ok {
		return img, nil
	}
	tile, err := portraitTile(ctx, s.c, card.p.ID, a, faceCardSide)
	if err != nil {
		return nil, err
	}
	if len(card.crops) >= 24 {
		clear(card.crops)
	}
	card.crops[a.ID] = tile
	return tile, nil
}

func (t *Bot) faceCrop(ctx context.Context, s *faceSession, a immich.PersonAsset) ([]byte, error) {
	tile, err := t.faceCropImage(ctx, s, a)
	if err != nil {
		return nil, err
	}
	return encodeFace(tile)
}

func (t *Bot) facePhoto(ctx context.Context, s *faceSession, step int) {
	card := s.card
	n := len(card.assets)
	first := 0
	if card.coverJPEG != nil {
		first = -1
	}
	if n == 0 {
		return
	}

	card.idx += step
	switch {
	case card.idx >= n:
		if card.cursor != "" {
			more, next, err := s.c.PersonAssets(ctx, card.p.ID, card.cursor, faceAssetsPage)
			if err != nil {
				t.logger.Warn("face more assets failed", "err", err)
				s.notice = s.l.T("face.api_failed")
			} else {
				rand.Shuffle(len(more), func(i, j int) { more[i], more[j] = more[j], more[i] })
				card.assets = append(card.assets, more...)
				card.cursor = next
				if next == "" {
					card.total = len(card.assets)
				}
				n = len(card.assets)
			}
		}
		if card.idx >= n {
			card.idx = first
		}
	case card.idx < first:
		card.idx = n - 1
	}
	t.faceShowCard(ctx, s, step)
}

func faceBirthLabel(raw *string) string {
	if raw == nil || *raw == "" {
		return ""
	}
	d, err := time.Parse("2006-01-02", *raw)
	if err != nil {
		return *raw
	}
	return d.Format("02.01.2006")
}

func (t *Bot) faceCardText(s *faceSession, hasPhoto bool) string {
	l, card := s.l, s.card
	var b strings.Builder

	// a notice shows once
	if s.notice != "" {
		b.WriteString(s.notice + "\n\n")
		s.notice = ""
	}

	pos, total := s.pos+1, max(len(s.list), 1)
	if card.p.Name == "" {
		b.WriteString(l.T("face.card_unnamed", pos, total))
	} else {
		b.WriteString(l.T("face.card_named", esc(truncateRunes(card.p.Name, 60)), pos, total))
	}
	if card.p.IsHidden {
		b.WriteString(l.T("face.card_hidden_mark"))
	}
	b.WriteString("\n")

	switch {
	case hasPhoto && card.view > faceViewOne && len(card.assets) == 0:
		// only videos, the grid holds the cover frame alone
		b.WriteString(l.T("face.card_cover", card.total) + "\n")
	case hasPhoto && card.view > faceViewOne:
		start := card.gridOffset(card.page) + 1
		end := min(card.gridOffset(card.page)+card.gridCount(card.page), card.total)
		b.WriteString(l.T("face.grid_photo", start, end, card.total) + "\n")
	case hasPhoto && card.idx < 0:
		b.WriteString(l.T("face.card_cover", card.total) + "\n")
	case hasPhoto:
		b.WriteString(l.T("face.card_photo", card.idx+1, card.total))
		if d, ok := card.assets[card.idx].Taken(); ok {
			b.WriteString(l.T("face.card_taken", d.Format("02.01.2006")))
		}
		b.WriteString("\n")
	default:
		b.WriteString(l.T("face.no_crop") + "\n")
	}

	birth := faceBirthLabel(card.p.BirthDate)
	if birth == "" {
		birth = l.T("face.birth_none")
	}
	b.WriteString(l.T("face.card_birth", birth))

	if card.p.Name == "" {
		b.WriteString("\n\n" + l.T("face.hint_unnamed"))
	}
	if card.view > faceViewOne {
		b.WriteString("\n" + l.T("face.grid_hint"))
	}
	return b.String()
}

func (s *faceSession) cbg(action string) string {
	return fmt.Sprintf("f:%s.%d", action, s.gen)
}

func (s *faceSession) cbgIndex(action string, i int) string {
	return fmt.Sprintf("f:%s.%d:%d", action, s.gen, i)
}

func (s *faceSession) backData() string {
	if s.kind == kindQueue {
		return "f:m"
	}
	return fmt.Sprintf("f:l:%d", s.page)
}

// faceCardKeyboard: photo navigation right under the photo, then back and skip, the cover, the view, the rest
func faceCardKeyboard(s *faceSession) *models.InlineKeyboardMarkup {
	l, card := s.l, s.card
	var rows [][]models.InlineKeyboardButton

	if len(card.assets) > 0 {
		counter := fmt.Sprintf("%d / %d", card.idx+1, card.total)
		if card.idx < 0 {
			counter = l.T("face.btn_counter_cover")
		}
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("face.btn_prev"), CallbackData: "f:pv"},
			{Text: counter, CallbackData: "f:z"},
			{Text: l.T("face.btn_next"), CallbackData: "f:nx"},
		})
	}
	rows = append(rows, faceSkipRow(s)...)

	if len(card.assets) > 0 {
		switch {
		case card.idx < 0:
			rows = append(rows, btn(l.T("face.btn_cover_current"), "f:z"))
		case card.cover == card.assets[card.idx].ID:
			rows = append(rows, btn(l.T("face.btn_cover_on"), "f:z"))
		default:
			rows = append(rows, btn(l.T("face.btn_cover"), s.cbg("cv")))
		}
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("face.view_4"), CallbackData: "f:v4"},
			{Text: l.T("face.view_6"), CallbackData: "f:v6"},
		})
	}
	return kb(append(rows, faceActionRows(s)...)...)
}

// keeps the card actions and adds a star per face, a tap sets the cover right away
func faceGridKeyboard(s *faceSession) *models.InlineKeyboardMarkup {
	l, card := s.l, s.card
	var rows [][]models.InlineKeyboardButton

	pages := card.gridPages()
	if pages > 1 || card.cursor != "" {
		counter := fmt.Sprintf("%d / %d", card.page+1, pages)
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("face.btn_prev"), CallbackData: "f:vp"},
			{Text: counter, CallbackData: "f:z"},
			{Text: l.T("face.btn_next"), CallbackData: "f:vn"},
		})
	}
	rows = append(rows, faceSkipRow(s)...)

	start := card.gridOffset(card.page)
	var stars []models.InlineKeyboardButton
	for i := start; i < min(start+card.gridCount(card.page), len(card.assets)); i++ {
		if card.assets[i].ID == card.cover {
			continue
		}
		stars = append(stars, models.InlineKeyboardButton{
			Text:         fmt.Sprintf("⭐ %d", i-start+1),
			CallbackData: s.cbgIndex("cvi", i),
		})
	}
	// the buttons follow the grid columns, a 2x2 grid gets two per row
	rows = append(rows, chunk(stars, gridCols(card.view))...)

	if len(card.assets) > 0 {
		views := []models.InlineKeyboardButton{{Text: l.T("face.view_one"), CallbackData: "f:v1"}}
		if card.view == faceView6 {
			views = append(views, models.InlineKeyboardButton{Text: l.T("face.view_4"), CallbackData: "f:v4"})
		} else {
			views = append(views, models.InlineKeyboardButton{Text: l.T("face.view_6"), CallbackData: "f:v6"})
		}
		rows = append(rows, views)
	}
	return kb(append(rows, faceActionRows(s)...)...)
}

// is the queue step on its own row, other lists have no next person
func faceSkipRow(s *faceSession) [][]models.InlineKeyboardButton {
	if s.kind != kindQueue {
		return nil
	}
	skip := "face.btn_skip"
	if s.card.p.Name != "" {
		skip = "face.btn_following"
	}
	return [][]models.InlineKeyboardButton{btn(s.l.T(skip), s.cbg("sk"))}
}

func faceActionRows(s *faceSession) [][]models.InlineKeyboardButton {
	l, card := s.l, s.card
	nameKey := "face.btn_name"
	if card.p.Name != "" {
		nameKey = "face.btn_rename"
	}
	mergeKey := "face.btn_merge"
	if card.total > faceMergeWarn {
		mergeKey = "face.btn_merge_warn"
	}
	hide := models.InlineKeyboardButton{Text: l.T("face.btn_hide"), CallbackData: s.cbg("hd")}
	if card.p.IsHidden {
		hide = models.InlineKeyboardButton{Text: l.T("face.btn_unhide"), CallbackData: s.cbg("uh")}
	}
	return [][]models.InlineKeyboardButton{
		{
			{Text: l.T(nameKey), CallbackData: "f:nm"},
			{Text: l.T("face.btn_birth"), CallbackData: "f:bd"},
		},
		{
			{Text: l.T(mergeKey, card.total), CallbackData: "f:mg"},
			hide,
		},
		faceBackClose(l, l.T("face.btn_back"), s.backData()),
	}
}

// is the bottom row of a screen, faceWithClose sees f:c and adds nothing
func faceBackClose(l *i18n.Locale, back, data string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{
		{Text: back, CallbackData: data},
		{Text: l.T("common.btn_close"), CallbackData: "f:c"},
	}
}

// redraws the card text and buttons under the photo that is already there
func (t *Bot) faceCaption(ctx context.Context, s *faceSession) {
	if s.card.view > faceViewOne {
		t.faceShowGrid(ctx, s)
		return
	}
	if !s.cardPhoto {
		// a sheet or a collage is on screen, the card frame has to come back
		t.faceShowCard(ctx, s, 1)
		return
	}
	s.mode = faceModeCard
	t.faceRender(ctx, s, faceScreen{
		text: t.faceCardText(s, s.isPhoto),
		kb:   faceCardKeyboard(s),
		keep: true,
	})
}

func (t *Bot) faceSetCover(ctx context.Context, s *faceSession, answer *string) {
	card := s.card
	if len(card.assets) == 0 || card.idx < 0 {
		return
	}
	id := card.assets[card.idx].ID
	if card.cover == id {
		*answer = s.l.T("face.cover_already")
		return
	}
	if _, err := s.c.UpdatePerson(ctx, card.p.ID, immich.PersonPatch{FeatureFaceAssetID: &id}); err != nil {
		t.logger.Warn("face cover failed", "err", err)
		*answer = s.l.T("face.api_failed")
		return
	}
	t.faceApplyCover(ctx, s, card.idx)
	*answer = s.l.T("face.cover_set")
	t.faceCaption(ctx, s)
}

func (t *Bot) faceAskHide(ctx context.Context, s *faceSession) {
	l := s.l
	name := s.card.p.Name
	if name == "" {
		name = l.T("face.hide_unnamed")
	}
	s.mode = faceModeHide
	t.faceRender(ctx, s, faceScreen{
		text: l.T("face.confirm_hide", esc(truncateRunes(name, 40))),
		kb: kb(
			btn(l.T("face.btn_confirm_hide"), s.cbg("hdy")),
			btn(l.T("face.btn_cancel"), s.cbg("hdn")),
		),
		keep: true,
	})
}

func (t *Bot) faceSetHidden(ctx context.Context, s *faceSession, hide bool, answer *string) {
	card := s.card
	p, err := s.c.UpdatePerson(ctx, card.p.ID, immich.PersonPatch{IsHidden: &hide})
	if err != nil {
		t.logger.Warn("face hide failed", "err", err)
		*answer = s.l.T("face.api_failed")
		return
	}
	s.patchPerson(p)
	s.dropPerson(p.ID, false)

	*answer = s.l.T("face.unhidden_done")
	if hide {
		*answer = s.l.T("face.hidden_done")
	}
	t.faceNext(ctx, s, true, answer)
}

func (t *Bot) faceAskName(ctx context.Context, s *faceSession) {
	text := s.l.T("face.ask_name")
	if s.card.p.Name != "" {
		text = s.l.T("face.ask_rename", esc(truncateRunes(s.card.p.Name, 60)))
	}
	if s.notice != "" {
		text = s.notice + "\n\n" + text
		s.notice = ""
	}
	s.mode = faceModeName
	t.faceRender(ctx, s, faceScreen{
		text: text,
		kb:   kb(btn(s.l.T("face.btn_cancel"), "f:nmc")),
		keep: true,
	})
}

func (t *Bot) faceApplyName(ctx context.Context, s *faceSession, raw string) {
	card := s.card
	name := strings.Join(strings.Fields(raw), " ")
	if !s.takesName() {
		return
	}
	if name == "" || utf8.RuneCountInString(name) > faceMaxName {
		s.notice = s.l.T("face.name_bad")
		if s.mode == faceModeName {
			t.faceAskName(ctx, s)
			return
		}
		t.faceCaption(ctx, s)
		return
	}
	if name == card.p.Name {
		t.faceCaption(ctx, s)
		return
	}

	var dups []immich.Person
	for _, p := range s.people {
		if p.ID != card.p.ID && !p.IsHidden && p.Name != "" && namematch.Similar(name, p.Name) {
			dups = append(dups, p)
		}
	}
	if len(dups) == 0 {
		t.faceSetName(ctx, s, name)
		return
	}

	s.pendingName, s.dups = name, dups[:min(len(dups), facePageSize)]
	s.mode = faceModeDup

	photo, rows := t.faceSheet(ctx, s, s.dups, 0, "dm")
	rows = append(rows,
		btn(s.l.T("face.btn_dup_keep"), "f:dk"),
		btn(s.l.T("face.btn_dup_other"), "f:dc"),
	)
	t.faceRender(ctx, s, faceScreen{
		text:  s.l.T("face.dup_text", esc(truncateRunes(name, 60))),
		photo: photo,
		kb:    kb(rows...),
		keep:  photo == nil,
	})
}

func (t *Bot) faceSetName(ctx context.Context, s *faceSession, name string) {
	card := s.card
	p, err := s.c.UpdatePerson(ctx, card.p.ID, immich.PersonPatch{Name: &name})
	if err != nil {
		t.logger.Warn("face rename failed", "err", err)
		s.notice = s.l.T("face.api_failed")
		t.faceCaption(ctx, s)
		return
	}
	card.p = p
	s.patchPerson(p)
	s.pendingName = ""
	t.faceCaption(ctx, s)
}

func (t *Bot) faceDupCallback(ctx context.Context, s *faceSession, action, arg string, answer *string) {
	if s.mode != faceModeDup {
		return
	}
	switch action {
	case "dm":
		i, err := strconv.Atoi(arg)
		if err != nil || i < 0 || i >= len(s.dups) {
			return
		}
		t.faceMergeCheck(ctx, s, s.dups[i], answer)
	case "dk":
		t.faceSetName(ctx, s, s.pendingName)
	case "dc":
		s.pendingName = ""
		if !s.cardPhoto {
			t.faceShowCard(ctx, s, 1)
		}
		t.faceAskName(ctx, s)
	}
}

func daysIn(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

var birthLayouts = []string{"2.1.2006", "2006-1-2", "2/1/2006", "2.1.06"}

// reads a date typed by hand, two digit years that land in the future belong to the last century
func parseBirth(text string, now time.Time) (string, bool) {
	text = strings.TrimSpace(text)
	for _, layout := range birthLayouts {
		d, err := time.Parse(layout, text)
		if err != nil {
			continue
		}
		if strings.HasSuffix(layout, "06") && !strings.HasSuffix(layout, "2006") && d.After(now) {
			d = d.AddDate(-100, 0, 0)
		}
		if d.After(now) || d.Year() < 1800 {
			return "", false
		}
		return d.Format("2006-01-02"), true
	}
	return "", false
}

func (t *Bot) faceSetBirth(ctx context.Context, s *faceSession, date string) bool {
	card := s.card
	patch := immich.PersonPatch{BirthDate: &date}
	if date == "" {
		patch = immich.PersonPatch{ClearBirthDate: true}
	}
	p, err := s.c.UpdatePerson(ctx, card.p.ID, patch)
	if err != nil {
		t.logger.Warn("face birth date failed", "err", err)
		return false
	}
	card.p = p
	s.patchPerson(p)
	return true
}

func (t *Bot) faceBirthCallback(ctx context.Context, s *faceSession, action, arg string, answer *string) {
	now := time.Now()
	n, _ := strconv.Atoi(arg)
	bd := &s.bd

	picking := s.mode == faceModeBirth
	if action != "bd" && action != "bdr" && !picking && s.mode != faceModeBirthText {
		return
	}

	switch action {
	case "bd":
		*bd = faceBirth{}
		s.mode = faceModeBirth
	case "bdd":
		if !picking || bd.stage != 0 || n < 1900 || n > now.Year()-now.Year()%10 || n%10 != 0 {
			return
		}
		bd.decade, bd.stage = n, 1
	case "bdy":
		if !picking || bd.stage != 1 || n < bd.decade || n > bd.decade+9 || n > now.Year() {
			return
		}
		bd.year, bd.stage = n, 2
	case "bdm":
		if !picking || bd.stage != 2 || n < 1 || n > 12 || (bd.year == now.Year() && n > int(now.Month())) {
			return
		}
		bd.month, bd.stage = n, 3
	case "bdx":
		if !picking || bd.stage != 3 || n < 1 || n > daysIn(bd.year, bd.month) {
			return
		}
		d := time.Date(bd.year, time.Month(bd.month), n, 0, 0, 0, 0, time.UTC)
		if d.After(now) {
			return
		}
		if !t.faceSetBirth(ctx, s, d.Format("2006-01-02")) {
			*answer = s.l.T("face.api_failed")
			return
		}
		*answer = s.l.T("face.birth_saved")
		t.faceCaption(ctx, s)
		return
	case "bdb":
		if bd.stage == 0 {
			t.faceCaption(ctx, s)
			return
		}
		bd.stage--
	case "bdc":
		t.faceCaption(ctx, s)
		return
	case "bdr":
		if !t.faceSetBirth(ctx, s, "") {
			*answer = s.l.T("face.api_failed")
			return
		}
		*answer = s.l.T("face.birth_removed")
		t.faceCaption(ctx, s)
		return
	case "bdt":
		s.mode = faceModeBirthText
		t.faceBirthPrompt(ctx, s)
		return
	}
	t.faceBirthShow(ctx, s)
}

func (t *Bot) faceBirthTyped(ctx context.Context, s *faceSession, text string) {
	date, ok := parseBirth(text, time.Now())
	if !ok {
		s.notice = s.l.T("face.birth_bad")
		t.faceBirthPrompt(ctx, s)
		return
	}
	if !t.faceSetBirth(ctx, s, date) {
		s.notice = s.l.T("face.api_failed")
	}
	t.faceCaption(ctx, s)
}

func (t *Bot) faceBirthPrompt(ctx context.Context, s *faceSession) {
	text := s.l.T("face.birth_text")
	if s.notice != "" {
		text = s.notice + "\n\n" + text
		s.notice = ""
	}
	t.faceRender(ctx, s, faceScreen{
		text: text,
		kb:   kb(btn(s.l.T("face.btn_cancel"), "f:bdc"), faceBackClose(s.l, s.l.T("face.btn_back"), "f:bd")),
		keep: true,
	})
}

func monthNames(l *i18n.Locale) []string {
	names := strings.Split(l.T("face.months_short"), "|")
	if len(names) == 12 {
		return names
	}
	names = make([]string, 12)
	for i := range names {
		names[i] = strconv.Itoa(i + 1)
	}
	return names
}

func chunk(buttons []models.InlineKeyboardButton, size int) [][]models.InlineKeyboardButton {
	var rows [][]models.InlineKeyboardButton
	for len(buttons) > size {
		rows, buttons = append(rows, buttons[:size]), buttons[size:]
	}
	if len(buttons) > 0 {
		rows = append(rows, buttons)
	}
	return rows
}

func (t *Bot) faceBirthShow(ctx context.Context, s *faceSession) {
	l, bd, now := s.l, s.bd, time.Now()
	var text string
	var items []models.InlineKeyboardButton
	perRow := 3

	switch bd.stage {
	case 0:
		text = l.T("face.birth_decade")
		for d := 1900; d <= now.Year()-now.Year()%10; d += 10 {
			items = append(items, models.InlineKeyboardButton{Text: l.T("face.decade", d), CallbackData: fmt.Sprintf("f:bdd:%d", d)})
		}
	case 1:
		text = l.T("face.birth_year", l.T("face.decade", bd.decade))
		perRow = 5
		for y := bd.decade; y <= min(bd.decade+9, now.Year()); y++ {
			items = append(items, models.InlineKeyboardButton{Text: strconv.Itoa(y), CallbackData: fmt.Sprintf("f:bdy:%d", y)})
		}
	case 2:
		text = l.T("face.birth_month", bd.year)
		last := 12
		if bd.year == now.Year() {
			last = int(now.Month())
		}
		for m, name := range monthNames(l)[:last] {
			items = append(items, models.InlineKeyboardButton{Text: name, CallbackData: fmt.Sprintf("f:bdm:%d", m+1)})
		}
	default:
		text = l.T("face.birth_day", monthNames(l)[bd.month-1], bd.year)
		perRow = 7
		last := daysIn(bd.year, bd.month)
		if bd.year == now.Year() && bd.month == int(now.Month()) {
			last = now.Day()
		}
		for d := 1; d <= last; d++ {
			items = append(items, models.InlineKeyboardButton{Text: strconv.Itoa(d), CallbackData: fmt.Sprintf("f:bdx:%d", d)})
		}
	}

	rows := chunk(items, perRow)
	if bd.stage == 0 {
		rows = append(rows, btn(l.T("face.btn_birth_manual"), "f:bdt"))
	}
	if s.card.p.BirthDate != nil {
		rows = append(rows, btn(l.T("face.btn_birth_clear"), "f:bdr"))
	}
	rows = append(rows,
		btn(l.T("face.btn_cancel"), "f:bdc"),
		faceBackClose(l, l.T("face.btn_back"), "f:bdb"),
	)
	t.faceRender(ctx, s, faceScreen{text: text, kb: kb(rows...), keep: true})
}
