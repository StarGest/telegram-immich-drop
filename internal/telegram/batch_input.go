package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geocoder"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func (t *Bot) handleBatchPendingInput(ctx context.Context, msg *models.Message, user db.User, pending db.PendingInput) bool {
	if pending.BatchID == nil {
		return false
	}

	batch, ok, err := t.db.BatchByID(ctx, *pending.BatchID)
	if err != nil || !ok {
		t.clearPending(ctx, user.TgID)
		return false
	}

	switch pending.Kind {
	case db.PendingDate:
		t.applyDateInput(ctx, msg, user, batch, pending)
		return true
	case db.PendingGeoText:
		t.applyGeoText(ctx, msg, user, batch, pending)
		return true
	case db.PendingDesc:
		t.applyDescription(ctx, msg, user, batch, pending)
		return true
	case db.PendingAlbumName:
		t.createAlbumFromInput(ctx, msg, user, batch, pending)
		return true
	}
	return false
}

func (t *Bot) applyDateInput(ctx context.Context, msg *models.Message, user db.User, batch db.Batch, pending db.PendingInput) {
	l := t.loc(user)
	loc := loadZone(batch.Timezone)
	if loc == nil {
		loc = t.cfg.DefaultTimezone
	}

	parsed, ok := parseDateInput(strings.TrimSpace(msg.Text), loc)
	if !ok {
		t.editCardMessage(ctx, batch,
			l.T("binput.date_format"),
			cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
		return
	}

	err := t.applyDate(ctx, user, batch, parsed, false)
	if err != nil && !errors.Is(err, errReplaceAsked) {
		t.sendText(ctx, msg.Chat.ID, l.T("binput.connect_immich"))
		return
	}

	t.finishInput(ctx, msg, user, batch)
	if err == nil {
		t.autoRegeo(user, batch.BatchID)
	}
}

func (t *Bot) applyGeoText(ctx context.Context, msg *models.Message, user db.User, batch db.Batch, _ db.PendingInput) {
	l := t.loc(user)
	query := strings.TrimSpace(msg.Text)
	if query == "" {
		t.showCardNotice(ctx, l, batch, l.T("binput.empty_query"))
		return
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.showCardNotice(ctx, l, batch, l.T("binput.connect_immich"))
		return
	}

	t.deleteInputMessage(ctx, msg)
	t.showGeoSearching(ctx, l, batch, l.T("binput.searching_address", esc(truncateRunes(query, 80))))

	t.spawn(func(ctx context.Context) { t.runGeoSearch(ctx, user, batch, apiKey, query) })
}

func (t *Bot) runGeoSearch(ctx context.Context, user db.User, batch db.Batch, apiKey, query string) {
	l := t.loc(user)
	searchCtx, cancel, token := t.beginGeoSearch(ctx, batch.BatchID)
	defer cancel()
	defer t.finishGeoSearch(batch.BatchID, token)

	places, err := t.geocoder.Search(searchCtx, apiKey, l.Code, query)
	if t.geoSearchStopped(searchCtx, l, batch) {
		return
	}
	if err != nil {
		t.logger.Warn("search places failed", "provider", t.cfg.Geocoder, "err", err)
		t.showCardNotice(ctx, l, batch, l.T("binput.address_search_failed"))
		return
	}

	if len(places) == 0 {
		places = t.searchPlacesByParts(searchCtx, l, batch, apiKey, query)
		if t.geoSearchStopped(searchCtx, l, batch) {
			return
		}
		if len(places) == 0 {
			t.showCardNotice(ctx, l, batch,
				l.T("binput.nothing_found"))
			return
		}
		t.askGeoOptions(ctx, l, batch, query, places)
		return
	}

	t.applyPlace(ctx, user, batch, places[0])
}

func (t *Bot) geoSearchStopped(ctx context.Context, l *i18n.Locale, batch db.Batch) bool {
	err := ctx.Err()
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.showCardNotice(context.Background(), l, batch,
			l.T("binput.search_timeout"))
	}
	return true
}

func (t *Bot) showGeoSearching(ctx context.Context, l *i18n.Locale, batch db.Batch, text string) {
	t.editCardMessage(ctx, batch,
		text+l.T("binput.may_take_a_while"),
		cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
}

func (t *Bot) applyPlace(ctx context.Context, user db.User, batch db.Batch, place geocoder.Place) {
	root := rootManualAddress + truncateRunes(place.DisplayName(), 100)

	t.applyGeoCoordinates(ctx, batch.ChatID, user, batch, place.Latitude, place.Longitude, root)
	t.clearPending(ctx, user.TgID)
}

func (t *Bot) askGeoOptions(ctx context.Context, l *i18n.Locale, batch db.Batch, query string, places []geocoder.Place) {
	t.setGeoOptions(batch.BatchID, places)

	rows := make([][]models.InlineKeyboardButton, 0, len(places)+2)
	for i, place := range places {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         truncateRunes(place.DisplayName(), 48),
			CallbackData: fmt.Sprintf("b:%d:geop:%d", batch.BatchID, i),
		}})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{{
			Text:         l.T("binput.btn_retype_address"),
			CallbackData: fmt.Sprintf("b:%d:geo", batch.BatchID),
		}},
		[]models.InlineKeyboardButton{{
			Text:         l.T("binput.btn_cancel"),
			CallbackData: fmt.Sprintf("b:%d:cancel", batch.BatchID),
		}},
	)

	t.editCardMessage(ctx, batch, l.T("binput.similar_places", esc(truncateRunes(query, 60))),
		&models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (t *Bot) applyGeoOption(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, raw string) {
	index, err := strconv.Atoi(raw)
	if err != nil {
		return
	}
	place, ok := t.geoOption(batch.BatchID, index)
	if !ok {
		t.editCard(ctx, batch)
		return
	}

	root := rootManualAddress + truncateRunes(place.DisplayName(), 100)
	t.clearPending(ctx, user.TgID)
	t.applyGeoCoordinates(ctx, t.chatIDOf(cq), user, batch, place.Latitude, place.Longitude, root)
}

func (t *Bot) searchPlacesByParts(ctx context.Context, l *i18n.Locale, batch db.Batch, apiKey, query string) []geocoder.Place {
	parts := queryParts(query)
	var found []geocoder.Place

	for i, candidate := range parts {
		if ctx.Err() != nil {
			return nil
		}
		t.showGeoSearching(ctx, l, batch, l.T("binput.searching_parts", esc(truncateRunes(candidate, 60)), i+1, len(parts)))

		places, err := t.geocoder.Search(ctx, apiKey, l.Code, candidate)
		if err != nil {
			t.logger.Debug("search places by part failed", "query", candidate, "err", err)
			continue
		}
		for _, place := range places {
			found = append(found, place)
		}
		found = geocoder.Unique(found)
		if len(found) >= 5 {
			return found[:5]
		}
	}
	return found
}

func queryParts(query string) []string {
	parts := []string{}
	for _, chunk := range strings.Split(query, ",") {
		chunk = strings.TrimSpace(chunk)
		if chunk != "" {
			parts = append(parts, chunk)
		}
	}
	if len(parts) == 0 {
		return nil
	}

	var out []string
	seen := map[string]bool{strings.TrimSpace(query): true}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	for i := len(parts) - 1; i >= 1; i-- {
		add(strings.Join(parts[:i], ", "))
	}
	for _, part := range parts {
		words := strings.Fields(part)
		for n := len(words) - 1; n >= 1; n-- {
			add(strings.Join(words[:n], " "))
		}
	}
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func (t *Bot) deleteInputMessage(ctx context.Context, msg *models.Message) {
	if msg == nil {
		return
	}
	if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
		ChatID:    msg.Chat.ID,
		MessageID: msg.ID,
	}); err != nil {
		t.logger.Debug("delete input message failed", "err", err)
	}
}

func (t *Bot) applyGeoCoordinates(ctx context.Context, chatID any, user db.User, batch db.Batch, lat, lon float64, root string) {
	t.setGeoCoordinates(ctx, chatID, user, batch, lat, lon, root, false)
}

func (t *Bot) setGeoCoordinates(ctx context.Context, chatID any, user db.User, batch db.Batch, lat, lon float64, root string, force bool) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendText(ctx, chatID, l.T("binput.connect_immich"))
		return
	}
	client := t.immich.WithKey(apiKey)

	set := t.manualSet(ctx, client, batch.BatchID, fieldGeo, true)
	if !force && t.askReplace(ctx, l, batch, fieldGeo, set, func(ctx context.Context) {
		t.setGeoCoordinates(ctx, chatID, user, batch, lat, lon, root, true)
	}) {
		return
	}

	tzName, _ := t.tz.Resolve(lat, lon, time.Unix(batch.TargetTimestamp, 0))
	before := batch.TargetTimestamp

	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.Lat = &lat
		b.Lon = &lon
		b.GeoKind = geoKindManual
		b.GeoSender = false
		b.GeoDiff = 0
		b.GeoChain = ""
		b.GeoRoot = root
		b.Timezone = tzName
		b.ManualGeoOverride = true

		if !b.ManualDateOverride && b.NaiveExifLocal != nil {
			if zone := loadZone(tzName); zone != nil {
				if parsed, ok := parseNaiveIn(*b.NaiveExifLocal, zone); ok {
					b.TargetTimestamp = parsed.Unix()
				}
			}
		}
		return true
	})
	if !ok {
		t.sendText(ctx, chatID, l.T("bot.internal_error"))
		return
	}
	batch = fresh

	t.writeSet(ctx, client, batch.BatchID, set, force, immich.AssetPatch{Latitude: &lat, Longitude: &lon})
	if batch.TargetTimestamp != before {
		if loc := loadZone(batch.Timezone); loc != nil {
			when := time.Unix(batch.TargetTimestamp, 0).In(loc)
			t.writeSet(ctx, client, batch.BatchID, t.manualSet(ctx, client, batch.BatchID, fieldDate, true), false, immich.AssetPatch{DateTimeOriginal: &when})
		}
	}

	if batch.MapMessageID != nil {
		if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
			ChatID:    batch.ChatID,
			MessageID: int(*batch.MapMessageID),
		}); err != nil {
			t.logger.Debug("delete map failed", "err", err)
		}
		if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
			b.MapMessageID = nil
			return true
		}); ok {
			batch = fresh
		}
	}

	t.editCard(ctx, batch)
}

func (t *Bot) applyDescription(ctx context.Context, msg *models.Message, user db.User, batch db.Batch, pending db.PendingInput) {
	l := t.loc(user)
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		t.showCardNotice(ctx, l, batch, l.T("binput.empty_description"))
		return
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendText(ctx, msg.Chat.ID, l.T("binput.connect_immich"))
		return
	}

	if err := t.saveDescription(ctx, user, batch, apiKey, text); err != nil {
		t.logger.Warn("update description failed", "batch_id", batch.BatchID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("binput.description_rejected"))
		return
	}

	t.finishInput(ctx, msg, user, batch)
}

func (t *Bot) saveDescription(ctx context.Context, user db.User, batch db.Batch, apiKey, text string) error {
	ids, err := t.db.AssetIDs(ctx, batch.BatchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batch.BatchID, "err", err)
	}
	if len(ids) > 0 {
		if err := t.immich.WithKey(apiKey).UpdateAssets(ctx, immich.AssetPatch{
			IDs:         ids,
			Description: &text,
		}); err != nil {
			return err
		}
	}

	t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.AppliedDescription = &text
		return true
	})
	if err := t.db.SetLastCaption(ctx, user.TgID, text, time.Now().Unix()); err != nil {
		t.logger.Warn("save last caption failed", "tg_id", user.TgID, "err", err)
	}
	return nil
}

func (t *Bot) createAlbumFromInput(ctx context.Context, msg *models.Message, user db.User, batch db.Batch, pending db.PendingInput) {
	l := t.loc(user)
	name := strings.TrimSpace(msg.Text)
	if name == "" {
		t.showCardNotice(ctx, l, batch, l.T("binput.empty_album_name"))
		return
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendText(ctx, msg.Chat.ID, l.T("binput.connect_immich"))
		return
	}

	ids, _ := t.db.AssetIDs(ctx, batch.BatchID)
	album, err := t.immich.WithKey(apiKey).CreateAlbum(ctx, name, "", ids)
	if err != nil {
		t.logger.Warn("create album failed", "batch_id", batch.BatchID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("binput.album_create_failed"))
		return
	}

	albumName := album.AlbumName
	if albumName == "" {
		albumName = name
	}
	albumID := album.ID
	t.setBatchAlbum(ctx, batch, &albumID, &albumName)
	if err := t.db.SetLastAlbum(ctx, user.TgID, albumID, albumName, time.Now().Unix()); err != nil {
		t.logger.Warn("save last album failed", "tg_id", user.TgID, "err", err)
	}

	t.finishInput(ctx, msg, user, batch)
}

func (t *Bot) askAlbum(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, page int) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("binput.connect_immich"), nil)
		return
	}

	albums, err := t.immich.WithKey(apiKey).ListAlbums(ctx)
	if err != nil {
		t.logger.Warn("list albums failed", "err", err)
		t.editMessage(ctx, cq, l.T("binput.albums_list_failed"), nil)
		return
	}

	empty := 0
	for _, a := range albums {
		if a.AssetCount == 0 {
			empty++
		}
	}
	t.logger.Info("albums listed", "batch_id", batch.BatchID, "count", len(albums), "empty", empty)

	perPage := t.cfg.AlbumPageSize
	if perPage < 1 {
		perPage = 20
	}

	pages := (len(albums) + perPage - 1) / perPage
	if pages == 0 {
		pages = 1
	}
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}

	start := page * perPage
	end := start + perPage
	if end > len(albums) {
		end = len(albums)
	}

	rows := make([][]models.InlineKeyboardButton, 0, perPage+4)
	for _, album := range albums[start:end] {
		name := album.AlbumName
		if utf8.RuneCountInString(name) > 28 {
			name = string([]rune(name)[:28]) + "…"
		}
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         name,
			CallbackData: fmt.Sprintf("al:%d:%s", batch.BatchID, album.ID),
		}})
	}

	if pages > 1 {
		nav := make([]models.InlineKeyboardButton, 0, 3)
		if page > 0 {
			nav = append(nav, models.InlineKeyboardButton{
				Text: "⬅️", CallbackData: fmt.Sprintf("al:%d:page:%d", batch.BatchID, page-1),
			})
		}
		nav = append(nav, models.InlineKeyboardButton{
			Text: fmt.Sprintf("%d/%d", page+1, pages), CallbackData: fmt.Sprintf("al:%d:page:%d", batch.BatchID, page),
		})
		if page < pages-1 {
			nav = append(nav, models.InlineKeyboardButton{
				Text: "➡️", CallbackData: fmt.Sprintf("al:%d:page:%d", batch.BatchID, page+1),
			})
		}
		rows = append(rows, nav)
	}

	rows = append(rows,
		[]models.InlineKeyboardButton{{
			Text:         l.T("binput.btn_create_new"),
			CallbackData: fmt.Sprintf("al:%d:new", batch.BatchID),
		}},
	)

	if lastAlbumActive(user, batch, time.Now()) {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         lastAlbumButton(l, user),
			CallbackData: fmt.Sprintf("b:%d:albumlast", batch.BatchID),
		}})
	}

	rows = append(rows,
		[]models.InlineKeyboardButton{{
			Text:         l.T("binput.btn_no_album"),
			CallbackData: fmt.Sprintf("al:%d:none", batch.BatchID),
		}},
		[]models.InlineKeyboardButton{{
			Text:         l.T("binput.btn_cancel"),
			CallbackData: fmt.Sprintf("b:%d:cancel", batch.BatchID),
		}},
	)

	text := l.T("binput.pick_album")
	if pages > 1 {
		text = l.T("binput.pick_album_page", page+1, pages)
	}
	t.editMessage(ctx, cq, text, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (t *Bot) handleAlbumCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, rest string) {
	l := t.loc(user)
	batchID, value, ok := parseBatchRef(rest)
	if !ok {
		return
	}

	batch, found, err := t.db.BatchByID(ctx, batchID)
	if err != nil || !found {
		return
	}
	if batch.TgID != user.TgID {
		return
	}

	switch {
	case value == "new":
		t.editCardMessage(ctx, batch,
			l.T("binput.ask_album_name"),
			cancelKeyboard(l, fmt.Sprintf("b:%d:cancel", batch.BatchID)))
		t.setPending(ctx, batch.TgID, db.PendingAlbumName, batch.BatchID)

	case strings.HasPrefix(value, "page:"):
		page, _ := strconv.Atoi(strings.TrimPrefix(value, "page:"))
		t.askAlbum(ctx, cq, user, batch, page)

	case value == "none":
		if batch.AlbumID != nil {
			apiKey, keyErr := t.userAPIKey(user)
			if keyErr != nil {
				t.editMessage(ctx, cq, l.T("binput.connect_immich"), nil)
				return
			}
			ids, _ := t.db.AssetIDs(ctx, batch.BatchID)
			if err := t.immich.WithKey(apiKey).RemoveFromAlbum(ctx, *batch.AlbumID, ids); err != nil {
				t.logger.Warn("remove from album failed", "batch_id", batch.BatchID, "err", err)
				t.editMessage(ctx, cq, l.T("binput.album_remove_failed"), nil)
				return
			}
		}

		t.editCard(ctx, t.setBatchAlbum(ctx, batch, nil, nil))

	default:
		t.applyAlbum(ctx, cq, user, batch, value)
	}
}

func (t *Bot) applyAlbum(ctx context.Context, cq *models.CallbackQuery, user db.User, batch db.Batch, albumID string) {
	l := t.loc(user)
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.editMessage(ctx, cq, l.T("binput.connect_immich"), nil)
		return
	}

	client := t.immich.WithKey(apiKey)
	ids, _ := t.db.AssetIDs(ctx, batch.BatchID)
	if len(ids) > 0 {
		if err := client.AddToAlbum(ctx, albumID, ids); err != nil {
			t.logger.Warn("add to album failed", "batch_id", batch.BatchID, "err", err)
			t.editMessage(ctx, cq, l.T("binput.album_add_failed"), nil)
			return
		}
	}

	albumName := l.T("binput.album_default_name")
	if albums, err := client.ListAlbums(ctx); err == nil {
		for _, album := range albums {
			if album.ID == albumID {
				albumName = album.AlbumName
				break
			}
		}
	}

	batch = t.setBatchAlbum(ctx, batch, &albumID, &albumName)
	if err := t.db.SetLastAlbum(ctx, user.TgID, albumID, albumName, time.Now().Unix()); err != nil {
		t.logger.Warn("save last album failed", "tg_id", user.TgID, "err", err)
	}

	t.editCard(ctx, batch)
}

func (t *Bot) setBatchAlbum(ctx context.Context, batch db.Batch, id, name *string) db.Batch {
	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.AlbumID = id
		b.AlbumName = name
		return true
	})
	if !ok {
		return batch
	}
	return fresh
}

func (t *Bot) finishInput(ctx context.Context, msg *models.Message, user db.User, batch db.Batch) {
	t.clearPending(ctx, user.TgID)

	if msg != nil {
		if _, err := t.api.DeleteMessage(ctx, &bot.DeleteMessageParams{
			ChatID:    msg.Chat.ID,
			MessageID: msg.ID,
		}); err != nil {
			t.logger.Debug("delete input message failed", "err", err)
		}
	}

	if fresh, found, err := t.db.BatchByID(ctx, batch.BatchID); err == nil && found {
		batch = fresh
	}

	t.editCard(ctx, batch)
}

func parseDateInput(text string, loc *time.Location) (time.Time, bool) {
	layouts := []string{
		"02.01.2006 15:04",
		"02.01.2006",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if parsed, err := time.ParseInLocation(layout, text, loc); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}
