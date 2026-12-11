package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

const (
	regeoMax = 5
	// candidates this close are the same place for a person
	regeoSameM = 200
)

// the best find of every source in the order of the chain; sources that agree are listed once
func (t *Bot) geoCandidates(ctx context.Context, batch db.Batch) []geoResult {
	scope := resolveScope{uploaderID: batch.TgID, senderID: batch.ForwardSenderTgID, batchID: batch.BatchID}
	target := batch.TargetTimestamp

	var all []geoResult
	if g, ok := t.duplicateGeo(ctx, batch); ok {
		all = append(all, g)
	}

	tr, trOK := t.trackerGeo(ctx, scope, target)
	if trOK && tr.Kind == geoKindConflict {
		trOK = false
	}
	im, imOK := t.immichGeo(ctx, scope, target)
	if trOK && imOK && absInt(im.Diff) < absInt(tr.Diff) {
		all = append(all, im, tr)
	} else {
		if trOK {
			all = append(all, tr)
		}
		if imOK {
			all = append(all, im)
		}
	}

	_, wideDur := t.geoWindows(ctx, scope.uploaderID)
	wide := int64(wideDur.Seconds())
	if scope.senderID != nil && *scope.senderID != scope.uploaderID {
		if b, ok := t.nearestGeoBatch(ctx, *scope.senderID, target, wide, batch.BatchID); ok {
			all = append(all, inheritedGeo(true, b, target))
		}
	}
	if b, ok := t.nearestGeoBatch(ctx, scope.uploaderID, target, wide, batch.BatchID); ok {
		all = append(all, inheritedGeo(false, b, target))
	}

	out := make([]geoResult, 0, len(all))
	for _, g := range all {
		same := false
		for _, o := range out {
			if geo.Distance(g.Lat, g.Lon, o.Lat, o.Lon) < regeoSameM {
				same = true
				break
			}
		}
		if !same && len(out) < regeoMax {
			out = append(out, g)
		}
	}
	return out
}

// a re-sent file whose place a person fixed in immich
func (t *Bot) duplicateGeo(ctx context.Context, batch db.Batch) (geoResult, bool) {
	user, ok, err := t.db.User(ctx, batch.TgID)
	if err != nil || !ok {
		return geoResult{}, false
	}
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return geoResult{}, false
	}
	rows, err := t.db.BatchAssets(ctx, batch.BatchID)
	if err != nil {
		return geoResult{}, false
	}

	var ids []string
	for _, a := range rows {
		if a.IsDuplicate && a.GeoOrigin != db.OriginExif && len(ids) < 10 {
			ids = append(ids, *a.ImmichAssetID)
		}
	}
	if len(ids) == 0 {
		return geoResult{}, false
	}
	bots, err := t.db.BotAssets(ctx, ids)
	if err != nil {
		return geoResult{}, false
	}
	client := t.immich.WithKey(apiKey)
	for _, id := range ids {
		info, err := client.AssetExif(ctx, id)
		if err != nil {
			continue
		}
		r, byBot := bots[id]
		if !geoTrusted(info, r, byBot) {
			continue
		}
		g := geoResult{Lat: *info.Lat, Lon: *info.Lon, Found: true, Kind: geoKindDup, Root: rootDup}
		if t.tz != nil {
			g.TzName, _ = t.tz.Resolve(g.Lat, g.Lon, time.Unix(batch.TargetTimestamp, 0))
		}
		return g, true
	}
	return geoResult{}, false
}

func (t *Bot) setRegeo(batchID int64, c []geoResult) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	rt.regeo = c
	rt.geoSync.Unlock()
}

func (t *Bot) regeoAt(batchID int64, i int) (geoResult, bool) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	defer rt.geoSync.Unlock()
	if i < 0 || i >= len(rt.regeo) {
		return geoResult{}, false
	}
	return rt.regeo[i], true
}

// the card shows a spinner line while the sources are asked
func (t *Bot) searchWithStage(ctx context.Context, l *i18n.Locale, batch db.Batch) []geoResult {
	t.setStage(batch.BatchID, l.T("regeo.stage"))
	t.editCard(ctx, batch)
	defer t.setStage(batch.BatchID, "")
	return t.geoCandidates(ctx, batch)
}

// the search may take longer than tg waits for a callback answer, so it runs in the background;
// a new search of the same batch cancels the old one
func (t *Bot) runRegeo(batchID int64, fn func(ctx context.Context) bool) {
	t.spawn(func(parent context.Context) {
		ctx, cancel, token := t.beginGeoSearch(parent, batchID)
		defer cancel()
		defer t.finishGeoSearch(batchID, token)
		if !fn(ctx) {
			t.redrawCard(context.WithoutCancel(ctx), batchID)
		}
	})
}

func (t *Bot) startRegeo(user db.User, batch db.Batch, answer *string) {
	l := t.loc(user)
	*answer = l.T("regeo.searching")
	t.runRegeo(batch.BatchID, func(ctx context.Context) bool {
		cands := t.searchWithStage(ctx, l, batch)
		if ctx.Err() != nil {
			return false
		}
		if len(cands) == 0 {
			t.showCardNotice(ctx, l, batch, l.T("regeo.none"))
			return true
		}
		t.showRegeo(ctx, user, batch, cands)
		return true
	})
}

// runs after the date was changed by hand; says nothing unless a different place turns up
func (t *Bot) autoRegeo(user db.User, batchID int64) {
	t.runRegeo(batchID, func(ctx context.Context) bool {
		batch, ok, err := t.db.BatchByID(ctx, batchID)
		if err != nil || !ok || batch.ManualGeoOverride || batch.Status == db.BatchDeleted {
			return true
		}
		if loaded := batch.PhotosCount + batch.VideosCount - batch.FailedCount; loaded <= 0 || batch.GeoExifCount >= loaded {
			return true
		}

		cands := t.searchWithStage(ctx, t.loc(user), batch)
		if ctx.Err() != nil || len(cands) == 0 || sameAsCurrent(batch, cands[0], t.clusterRadius(user.GeoClusterRadiusM)) {
			return false
		}
		t.showRegeo(ctx, user, batch, cands)
		return true
	})
}

func sameAsCurrent(b db.Batch, g geoResult, radius float64) bool {
	if b.Lat == nil || b.Lon == nil {
		return false
	}
	return geo.Distance(*b.Lat, *b.Lon, g.Lat, g.Lon) <= radius
}

func (t *Bot) showRegeo(ctx context.Context, user db.User, batch db.Batch, cands []geoResult) {
	l := t.loc(user)
	t.setRegeo(batch.BatchID, cands)

	provider := user.MapProvider
	if provider == "" {
		provider = maps.Default
	}
	spot := func(lat, lon float64) string {
		if name := t.placeFor(ctx, user, db.Batch{Lat: &lat, Lon: &lon}); name != "" {
			return esc(name)
		}
		return fmt.Sprintf("%.5f, %.5f", lat, lon)
	}

	var out strings.Builder
	out.WriteString(l.T("regeo.title", time.Unix(batch.TargetTimestamp, 0).In(batchLoc(batch)).Format("02.01.2006 15:04")))
	row := make([]models.InlineKeyboardButton, 0, len(cands))
	for i, g := range cands {
		src := geoSourceText(l, db.Batch{
			GeoKind: g.Kind, GeoSender: g.Sender, GeoDiff: g.Diff,
			GeoChain: encodeGeoChain(g.Chain), GeoRoot: g.Root,
		})
		out.WriteString(l.T("regeo.item", i+1, spot(g.Lat, g.Lon), esc(src),
			esc(maps.URL(provider, g.Lat, g.Lon)), esc(maps.OpenLabel(l, provider))))
		row = append(row, models.InlineKeyboardButton{
			Text: strconv.Itoa(i + 1), CallbackData: fmt.Sprintf("b:%d:rg:%d", batch.BatchID, i),
		})
	}

	now := l.T("card.geo_unknown")
	if batch.Lat != nil && batch.Lon != nil {
		now = spot(*batch.Lat, *batch.Lon)
	}
	out.WriteString(l.T("regeo.now", now))

	t.editCardMessage(ctx, batch, out.String(), kb(row, btn(l.T("regeo.btn_keep"), fmt.Sprintf("b:%d:cancel", batch.BatchID))))
}

func (t *Bot) pickRegeo(ctx context.Context, user db.User, batch db.Batch, raw string) {
	i, err := strconv.Atoi(raw)
	g, ok := t.regeoAt(batch.BatchID, i)
	if err != nil || !ok {
		t.editCard(ctx, batch)
		return
	}
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		t.sendText(ctx, batch.ChatID, t.loc(user).T("binput.connect_immich"))
		return
	}
	client := t.immich.WithKey(apiKey)

	set := t.manualSet(ctx, client, batch.BatchID, fieldGeo, false)
	if t.askReplace(ctx, t.loc(user), batch, fieldGeo, set, func(ctx context.Context) {
		t.applyRegeo(ctx, user, client, batch, g, t.manualSet(ctx, client, batch.BatchID, fieldGeo, false), true)
	}) {
		return
	}
	t.applyRegeo(ctx, user, client, batch, g, set, false)
}

func (t *Bot) applyRegeo(ctx context.Context, user db.User, client *immich.Client, batch db.Batch, g geoResult, set targetSet, force bool) {
	before := batch.TargetTimestamp
	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		setGeoResult(b, g)
		b.GeoConfirmed = true
		if g.TzName != "" {
			b.Timezone = g.TzName
		}
		if !b.ManualDateOverride && b.NaiveExifLocal != nil {
			if zone := loadZone(b.Timezone); zone != nil {
				if parsed, ok := parseNaiveIn(*b.NaiveExifLocal, zone); ok {
					b.TargetTimestamp = parsed.Unix()
				}
			}
		}
		return true
	})
	if !ok {
		return
	}

	lat, lon := g.Lat, g.Lon
	t.writeSet(ctx, client, fresh.BatchID, set, force, immich.AssetPatch{Latitude: &lat, Longitude: &lon})
	if fresh.TargetTimestamp != before {
		when := time.Unix(fresh.TargetTimestamp, 0).In(t.batchZone(fresh))
		t.writeSet(ctx, client, fresh.BatchID, t.manualSet(ctx, client, fresh.BatchID, fieldDate, false), false, immich.AssetPatch{DateTimeOriginal: &when})
	}
	t.clearPending(ctx, user.TgID)
	t.editCard(ctx, fresh)
}
