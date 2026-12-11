package telegram

import (
	"context"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/exif"
)

// the card of a batch made only of re-sent files shows what immich holds, nothing is written back
const (
	dateAsImmich = "as_immich"
	dateDup      = "duplicate"
)

func (t *Bot) showImmichValues(ctx context.Context, batch *db.Batch) {
	if batch.DateSource == dateAsImmich {
		return
	}
	rows, err := t.db.BatchAssets(ctx, batch.BatchID)
	if err != nil || len(rows) == 0 {
		return
	}
	for _, a := range rows {
		if !a.IsDuplicate {
			return
		}
	}
	if batch.ManualDateOverride && batch.ManualGeoOverride {
		return
	}
	user, ok, err := t.db.User(ctx, batch.TgID)
	if err != nil || !ok {
		return
	}
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return
	}
	info, err := t.immich.WithKey(apiKey).AssetExif(ctx, *rows[0].ImmichAssetID)
	if err != nil {
		return
	}

	t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		// a value adopted from an edited duplicate is the same immich value, and it keeps
		// the batch protected when files of its own arrive later
		if !b.ManualDateOverride && b.DateSource != dateDup && !info.TakenAt.IsZero() {
			b.TargetTimestamp = info.TakenAt.Unix()
			b.NaiveExifLocal = nil
			b.DateSource = dateAsImmich
			if loadZone(info.TimeZone) != nil {
				b.Timezone = info.TimeZone
			}
		}
		if !b.ManualGeoOverride && b.GeoKind != geoKindDup {
			b.Lat, b.Lon = nil, nil
			if info.HasGeo() {
				lat, lon := *info.Lat, *info.Lon
				b.Lat, b.Lon = &lat, &lon
			}
			b.GeoKind, b.GeoRoot, b.GeoSender, b.GeoDiff, b.GeoChain = geoKindAsImmich, "", false, 0, ""
		}
		return true
	})
	if fresh, ok, err := t.db.BatchByID(ctx, batch.BatchID); err == nil && ok {
		*batch = fresh
	}
}

func geoLocked(b db.Batch) bool {
	return b.ManualGeoOverride || b.GeoConfirmed || b.GeoKind == geoKindExif || b.GeoKind == geoKindDup
}

func dateLocked(b db.Batch) bool {
	return b.ManualDateOverride || b.DateSource == "exif" || b.DateSource == dateDup
}

func setGeoResult(b *db.Batch, g geoResult) {
	b.GeoKind, b.GeoSender, b.GeoDiff, b.GeoRoot = g.Kind, g.Sender, g.Diff, g.Root
	b.GeoChain = encodeGeoChain(g.Chain)
	if !g.Found {
		b.Lat, b.Lon = nil, nil
		return
	}
	lat, lon := g.Lat, g.Lon
	b.Lat, b.Lon = &lat, &lon
}

// a re-sent file is never patched, but a person may have fixed its date or place in immich,
// and that beats whatever the bot guessed for the rest of the batch
func (t *Bot) adoptDuplicate(ctx context.Context, apiKey string, batch *db.Batch, assetID string, meta exif.Metadata) {
	t.reloadBatchMeta(ctx, batch)
	if dateLocked(*batch) && geoLocked(*batch) {
		return
	}
	client := t.immich.WithKey(apiKey)
	info, err := client.AssetExif(ctx, assetID)
	if err != nil {
		t.logger.Warn("duplicate info failed", "asset_id", assetID, "err", err)
		return
	}
	bots, err := t.db.BotAssets(ctx, []string{assetID})
	if err != nil {
		t.logger.Warn("bot assets failed", "asset_id", assetID, "err", err)
		return
	}
	r, byBot := bots[assetID]

	var fileDate *int64
	switch {
	case meta.DateTimeOriginal != nil:
		v := meta.DateTimeOriginal.Unix()
		fileDate = &v
	case meta.CreateDateUTC != nil:
		v := meta.CreateDateUTC.Unix()
		fileDate = &v
	}
	newDate := dateEdited(info, r, byBot, fileDate)
	newGeo := geoTrusted(info, r, byBot)
	if !newDate && !newGeo {
		return
	}

	var dateDone, geoDone bool
	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		if newDate && !dateLocked(*b) {
			b.TargetTimestamp = info.TakenAt.Unix()
			b.DateSource = dateDup
			b.NaiveExifLocal = nil
			if zone := loadZone(info.TimeZone); zone != nil {
				b.Timezone = info.TimeZone
			}
			dateDone = true
		}
		if newGeo && !geoLocked(*b) {
			lat, lon := *info.Lat, *info.Lon
			b.Lat, b.Lon = &lat, &lon
			b.GeoKind, b.GeoRoot, b.GeoSender, b.GeoDiff, b.GeoChain = geoKindDup, rootDup, false, 0, ""
			if t.tz != nil {
				if name, _ := t.tz.Resolve(lat, lon, time.Unix(b.TargetTimestamp, 0)); name != "" {
					b.Timezone = name
				}
			}
			geoDone = true
		}
		return dateDone || geoDone
	})
	if !ok {
		return
	}
	*batch = fresh

	// the date moved, so a geo guessed for the old one may be wrong; the search runs outside the batch lock
	if dateDone && !geoDone && !geoLocked(fresh) {
		scope := resolveScope{uploaderID: fresh.TgID, senderID: fresh.ForwardSenderTgID, batchID: fresh.BatchID}
		if g := t.resolveGeo(ctx, scope, fresh.TargetTimestamp); g.Found {
			if upd, ok := t.updateBatch(ctx, fresh.BatchID, func(b *db.Batch) bool {
				if b.TargetTimestamp != fresh.TargetTimestamp || geoLocked(*b) {
					return false
				}
				setGeoResult(b, g)
				return true
			}); ok {
				*batch = upd
				geoDone = true
			}
		}
	}
	if dateDone || geoDone {
		t.reapplyBatch(ctx, client, *batch, dateDone, geoDone)
	}
}
