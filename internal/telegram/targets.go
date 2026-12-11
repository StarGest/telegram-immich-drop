package telegram

import (
	"context"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

type field int

const (
	fieldGeo field = iota
	fieldDate
)

// what a change of date or place reaches inside a batch
type targetOpts struct {
	// files with their own exif take a value picked by hand, an automatic one leaves them alone
	own bool
	// re-sent files; only those whose immich value is a bot guess or empty are taken
	dups bool
}

type targetSet struct {
	ids []string
	// duplicates that keep their value in immich
	protected []string
}

func originOf(a db.BatchAsset, f field) string {
	if f == fieldGeo {
		return a.GeoOrigin
	}
	return a.DateOrigin
}

func (t *Bot) targets(ctx context.Context, client *immich.Client, batchID int64, f field, o targetOpts) targetSet {
	rows, err := t.db.BatchAssets(ctx, batchID)
	if err != nil {
		t.logger.Warn("batch assets failed", "batch_id", batchID, "err", err)
		return targetSet{}
	}

	var (
		out  targetSet
		dups []db.BatchAsset
	)
	for _, a := range rows {
		switch {
		case a.IsDuplicate:
			dups = append(dups, a)
		case o.own || originOf(a, f) != db.OriginExif:
			out.ids = append(out.ids, *a.ImmichAssetID)
		}
	}
	if len(dups) == 0 || !o.dups {
		return out
	}

	ids := make([]string, len(dups))
	for i, a := range dups {
		ids[i] = *a.ImmichAssetID
	}
	bots, err := t.db.BotAssets(ctx, ids)
	if err != nil {
		t.logger.Warn("bot assets failed", "batch_id", batchID, "err", err)
		return out
	}
	for _, a := range dups {
		id := *a.ImmichAssetID
		if originOf(a, f) == db.OriginExif {
			out.protected = append(out.protected, id)
			continue
		}
		info, err := client.AssetExif(ctx, id)
		if err != nil {
			t.logger.Warn("asset exif failed", "asset_id", id, "err", err)
			out.protected = append(out.protected, id)
			continue
		}
		r, byBot := bots[id]
		if dupHoldsValue(info, r, byBot, f) {
			out.protected = append(out.protected, id)
			continue
		}
		out.ids = append(out.ids, id)
	}
	return out
}

func dupHoldsValue(a immich.AssetExif, r db.BotAsset, byBot bool, f field) bool {
	if f == fieldGeo {
		return geoTrusted(a, r, byBot)
	}
	// a file the bot never saw has no record to compare with, so its date counts as set by the owner
	if !byBot {
		return !a.TakenAt.IsZero()
	}
	return dateEdited(a, r, byBot, nil)
}

func (t *Bot) batchZone(b db.Batch) *time.Location {
	if loc := loadZone(b.Timezone); loc != nil {
		return loc
	}
	return t.cfg.DefaultTimezone
}

// writes the current date and place of the card to the files that take them without asking
func (t *Bot) reapplyBatch(ctx context.Context, client *immich.Client, b db.Batch, date, place bool) {
	if date {
		set := t.targets(ctx, client, b.BatchID, fieldDate, targetOpts{})
		when := time.Unix(b.TargetTimestamp, 0).In(t.batchZone(b))
		if err := client.UpdateAssets(ctx, immich.AssetPatch{IDs: set.ids, DateTimeOriginal: &when}); err != nil {
			t.logger.Warn("reapply date failed", "batch_id", b.BatchID, "err", err)
		}
	}
	if place && b.Lat != nil && b.Lon != nil {
		set := t.targets(ctx, client, b.BatchID, fieldGeo, targetOpts{})
		if err := client.UpdateAssets(ctx, immich.AssetPatch{IDs: set.ids, Latitude: b.Lat, Longitude: b.Lon}); err != nil {
			t.logger.Warn("reapply geo failed", "batch_id", b.BatchID, "err", err)
		}
	}
}
