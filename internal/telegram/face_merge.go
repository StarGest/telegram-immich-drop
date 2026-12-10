package telegram

import (
	"context"
	"image"
	"math/rand/v2"
	"slices"
	"strconv"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/faces"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func (t *Bot) faceMergeCallback(ctx context.Context, s *faceSession, action, arg string, answer *string) {
	checking := s.mode == faceModeCheck
	switch {
	case action == "mg":
		t.faceMergeStart(ctx, s, answer)
	case action == "mgp" && s.mode == faceModePick:
		s.pickPage, _ = strconv.Atoi(arg)
		t.facePickShow(ctx, s)
	case action == "mgx" && s.mode == faceModePick:
		s.pickQuery, s.pickPage = "", 0
		t.facePickShow(ctx, s)
	case action == "mt" && s.mode == faceModePick:
		i, err := strconv.Atoi(arg)
		if err != nil || i < 0 || i >= len(s.pick) {
			return
		}
		t.faceMergeCheck(ctx, s, s.pick[i], answer)
	case action == "mb" && s.mode == faceModePick:
		t.faceCaption(ctx, s)
	case action == "mgy" && checking:
		t.faceMergeAsk(ctx, s)
	case action == "mgok" && s.mode == faceModeConfirm:
		t.faceMergeDo(ctx, s, answer)
	case action == "mgn" && s.mode == faceModeConfirm:
		s.mode = faceModeCheck
		t.faceRender(ctx, s, faceScreen{text: s.checkText, kb: s.checkKB, keep: true})
	case action == "mgm" && checking:
		t.faceMergeMore(ctx, s, answer)
	case action == "mgh" && checking:
		t.faceSetHidden(ctx, s, true, answer)
	case action == "mgc" && checking:
		t.faceShowCard(ctx, s, 1)
	}
}

func (t *Bot) faceMergeStart(ctx context.Context, s *faceSession, answer *string) {
	id := s.card.p.ID
	s.pickAll = faceSelect(faceNamed(s.people), func(p immich.Person) bool { return p.ID != id })
	if len(s.pickAll) == 0 {
		*answer = s.l.T("face.empty_list")
		return
	}
	s.pickQuery, s.pickPage = "", 0
	t.facePickShow(ctx, s)
}

func (t *Bot) facePickShow(ctx context.Context, s *faceSession) {
	s.mode = faceModePick
	s.pick = faceFilter(s.pickAll, s.pickQuery)

	items, from, pages := faceSlice(s.pick, s.pickPage)
	s.pickPage = from / facePageSize
	photo, rows := t.faceSheet(ctx, s, items, from, "mt")

	text := s.l.T("face.pick_text")
	if s.pickQuery != "" {
		text += "\n" + s.l.T("face.list_search", esc(s.pickQuery), len(s.pick))
	}

	if pages > 1 {
		rows = append(rows, facePager(s.l, s.pickPage, pages, "f:mgp"))
	}
	if s.pickQuery != "" {
		rows = append(rows, btn(s.l.T("face.btn_search_clear"), "f:mgx"))
	}
	rows = append(rows, faceBackClose(s.l, s.l.T("face.btn_back_card"), "f:mb"))
	t.faceRender(ctx, s, faceScreen{text: text, photo: photo, kb: kb(rows...), keep: photo == nil})
}

// shows the person that stays on top and the faces to be merged below, the merge cannot be undone
func (t *Bot) faceMergeCheck(ctx context.Context, s *faceSession, target immich.Person, answer *string) {
	card := s.card
	if len(card.assets) == 0 {
		*answer = s.l.T("face.no_faces")
		return
	}
	if _, err := t.api.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: s.chatID, Action: models.ChatActionUploadPhoto}); err != nil {
		t.logger.Debug("face chat action failed", "err", err)
	}

	assets, _, err := s.c.PersonAssets(ctx, target.ID, "", 6)
	if err != nil {
		t.logger.Warn("face target assets failed", "err", err)
		*answer = s.l.T("face.api_failed")
		return
	}
	// the cover goes first, it is the face the user knows this person by
	var tiles []image.Image
	if covers := t.personCovers(ctx, s, []immich.Person{target}); covers[0] != nil {
		tiles = append(tiles, covers[0])
	}
	tiles = append(tiles, portraitTiles(ctx, s.c, target.ID, assets[:min(len(assets), 3)])...)
	if len(tiles) == 0 {
		*answer = s.l.T("face.no_target_faces")
		return
	}

	s.target, s.targetTiles = target, tiles[:min(len(tiles), 3)]
	s.targetTotal = len(assets)
	if n, err := s.c.PersonAssetCount(ctx, target.ID); err == nil && n > 0 {
		s.targetTotal = n
	}
	s.shown = make(map[string]bool)

	var batch []immich.PersonAsset
	for _, i := range faces.PickSpread(len(card.assets), faces.MaxTiles) {
		batch = append(batch, card.assets[i])
	}
	t.faceShowCheck(ctx, s, batch, answer)
}

func (t *Bot) faceShowCheck(ctx context.Context, s *faceSession, batch []immich.PersonAsset, answer *string) {
	l, card := s.l, s.card
	tiles := portraitTiles(ctx, s.c, card.p.ID, batch)
	if len(tiles) == 0 {
		*answer = l.T("face.no_faces")
		return
	}
	name := truncateRunes(s.target.Name, 40)
	// the target count grows by every photo of the cluster, statistics and the merge agree on that
	after := s.targetTotal + card.total
	labels := faces.CompareLabels{
		Merge:   l.T("face.collage_merge_all", card.total, l.Plural("face.photo_plural", card.total), len(tiles)),
		Stays:   l.T("face.collage_stays"),
		Name:    name,
		Count:   l.T("face.collage_count", s.targetTotal, after, l.Plural("face.photo_plural", after)),
		Note:    l.T("face.collage_note", card.total, l.Plural("face.photo_plural", card.total), name),
		Warning: l.T("face.collage_warn"),
	}
	data, err := encodeFace(faces.Compare(s.targetTiles, tiles, labels))
	if err != nil {
		t.logger.Warn("face compare failed", "err", err)
		*answer = l.T("face.api_failed")
		return
	}
	for _, a := range batch {
		s.shown[a.ID] = true
	}
	s.mode = faceModeCheck

	text := l.T("face.check_all", esc(name), card.total)
	if card.total > faces.MaxTiles {
		text = l.T("face.check_part", esc(name), len(tiles), card.total)
	}

	rows := [][]models.InlineKeyboardButton{
		btn(l.T("face.btn_merge_yes", truncateRunes(s.target.Name, 24)), s.cbg("mgy")),
	}
	if card.total > faces.MaxTiles {
		rows = append(rows, btn(l.T("face.btn_more", faces.MaxTiles), "f:mgm"))
	}
	rows = append(rows,
		btn(l.T("face.btn_trash"), s.cbg("mgh")),
		btn(l.T("face.btn_cancel"), "f:mgc"),
	)
	s.checkText, s.checkKB = text, kb(rows...)
	t.faceRender(ctx, s, faceScreen{text: text, photo: data, kb: s.checkKB})
}

// is the last stop before an irreversible merge, the collage stays on screen
func (t *Bot) faceMergeAsk(ctx context.Context, s *faceSession) {
	l, card := s.l, s.card
	name := truncateRunes(s.target.Name, 40)
	s.mode = faceModeConfirm
	text := l.T("face.confirm_merge", esc(name), card.total, l.Plural("face.photo_plural", card.total))
	t.faceRender(ctx, s, faceScreen{
		text: text,
		kb: kb(
			btn(l.T("face.btn_confirm_merge", truncateRunes(s.target.Name, 24)), s.cbg("mgok")),
			faceBackClose(l, l.T("face.btn_confirm_back"), "f:mgn"),
		),
		keep: true,
	})
}

// takes photos that were not shown yet, once everything was seen the history starts over
func (t *Bot) faceMergeMore(ctx context.Context, s *faceSession, answer *string) {
	unseen := make([]immich.PersonAsset, 0, len(s.card.assets))
	for _, a := range s.card.assets {
		if !s.shown[a.ID] {
			unseen = append(unseen, a)
		}
	}
	if len(unseen) == 0 {
		clear(s.shown)
		unseen = slices.Clone(s.card.assets)
	}
	rand.Shuffle(len(unseen), func(i, j int) { unseen[i], unseen[j] = unseen[j], unseen[i] })

	if _, err := t.api.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: s.chatID, Action: models.ChatActionUploadPhoto}); err != nil {
		t.logger.Debug("face chat action failed", "err", err)
	}
	t.faceShowCheck(ctx, s, unseen[:min(len(unseen), faces.MaxTiles)], answer)
}

func (t *Bot) faceMergeDo(ctx context.Context, s *faceSession, answer *string) {
	card := s.card
	if err := s.c.MergePeople(ctx, s.target.ID, card.p.ID); err != nil {
		t.logger.Warn("face merge failed", "err", err)
		*answer = s.l.T("face.merge_failed")
		return
	}
	if err := t.db.ForgetPerson(ctx, card.p.ID); err != nil {
		t.logger.Warn("face forget merged failed", "err", err)
	}
	*answer = s.l.T("face.merged", truncateRunes(s.target.Name, 60))
	delete(s.counts, s.target.ID)
	s.dropPerson(card.p.ID, true)
	t.faceNext(ctx, s, true, answer)
}
