package telegram

import (
	"context"
	"slices"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const (
	rootImmich = "immich"
	// rings widen by this step up to the user window
	photoRing = int64(15 * 60)
	// rings to look at after the first hit, one photo alone proves little
	photoExtraRings = 2
	// nearest candidates only, the pairwise grouping is quadratic
	photoMaxCand = 400
)

type photoPoint struct {
	ID       string
	Lat, Lon float64
	At       int64
}

// widens the window ring by ring; a group of 2+ photos ends the search at once,
// a single hit gets photoExtraRings more rings to find company
func pickPhotoGeo(points []photoPoint, target, maxWindow, ring int64, radius float64) (photoPoint, bool) {
	if len(points) == 0 || maxWindow <= 0 || ring <= 0 {
		return photoPoint{}, false
	}

	var (
		found bool
		limit = maxWindow
	)
	for window := ring; ; window += ring {
		window = min(window, maxWindow)
		cands := within(points, target, window)
		if len(cands) > 0 {
			if !found {
				found = true
				limit = min(window+photoExtraRings*ring, maxWindow)
			}
			if best, size := bestGroup(cands, target, radius); size >= 2 {
				return best, true
			}
		}
		if window >= limit {
			break
		}
	}
	if !found {
		return photoPoint{}, false
	}
	best, _ := bestGroup(within(points, target, limit), target, radius)
	return best, true
}

func within(points []photoPoint, target, window int64) []photoPoint {
	out := make([]photoPoint, 0, len(points))
	for _, p := range points {
		if absInt(p.At-target) <= window {
			out = append(out, p)
		}
	}
	if len(out) > photoMaxCand {
		slices.SortFunc(out, func(a, b photoPoint) int {
			return int(absInt(a.At-target) - absInt(b.At-target))
		})
		out = out[:photoMaxCand]
	}
	return out
}

// the biggest group of photos lying within radius of each other; a tie goes to the group
// with the closer shot in time. returns the photo of that group nearest in time
func bestGroup(cands []photoPoint, target int64, radius float64) (photoPoint, int) {
	var (
		best     photoPoint
		bestSize int
		bestDiff int64
	)
	for _, c := range cands {
		var (
			size int
			near photoPoint
			diff int64 = -1
		)
		for _, o := range cands {
			if geo.Distance(c.Lat, c.Lon, o.Lat, o.Lon) > radius {
				continue
			}
			size++
			if d := absInt(o.At - target); diff < 0 || d < diff {
				near, diff = o, d
			}
		}
		if size > bestSize || (size == bestSize && diff < bestDiff) {
			best, bestSize, bestDiff = near, size, diff
		}
	}
	return best, bestSize
}

func (t *Bot) immichWindow(minutes int) time.Duration {
	if minutes > 0 {
		return time.Duration(minutes) * time.Minute
	}
	return t.cfg.ImmichGeoWindow
}

func (t *Bot) clusterRadius(meters int) float64 {
	if meters > 0 {
		return float64(meters)
	}
	return float64(t.cfg.GeoClusterRadius)
}

// photos already in the library of the uploader; the bot's own guesses are dropped so it never quotes itself
func (t *Bot) immichGeo(ctx context.Context, scope resolveScope, target int64) (geoResult, bool) {
	if t.immich == nil {
		return geoResult{}, false
	}
	user, ok, err := t.db.User(ctx, scope.uploaderID)
	if err != nil || !ok {
		return geoResult{}, false
	}
	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return geoResult{}, false
	}

	window := t.immichWindow(user.ImmichGeoWindowMinutes)
	maxWin := int64(window.Seconds())
	started := time.Now()
	items, err := t.immich.WithKey(apiKey).SearchTaken(ctx,
		time.Unix(target-maxWin, 0), time.Unix(target+maxWin, 0))
	if err != nil {
		t.logger.Warn("immich geo search failed", "tg_id", user.TgID, "err", err)
	}
	searched := time.Since(started)

	points := t.trustedPoints(ctx, items, t.batchAssetSet(ctx, scope.batchID))
	t.logger.Info("immich geo search", "window_min", window/time.Minute, "assets", len(items),
		"points", len(points), "search_ms", searched.Milliseconds(), "total_ms", time.Since(started).Milliseconds())
	p, ok := pickPhotoGeo(points, target, maxWin, photoRing, t.clusterRadius(user.GeoClusterRadiusM))
	if !ok {
		return geoResult{}, false
	}

	res := geoResult{
		Lat: p.Lat, Lon: p.Lon, Found: true,
		Kind: geoKindImmich, Diff: target - p.At, Root: rootImmich,
	}
	if t.tz != nil {
		res.TzName, _ = t.tz.Resolve(p.Lat, p.Lon, time.Unix(target, 0))
	}
	return res, true
}

// files of the batch itself carry the place being looked for, after a date change they would only echo it back
func (t *Bot) batchAssetSet(ctx context.Context, batchID int64) map[string]bool {
	if batchID <= 0 {
		return nil
	}
	ids, err := t.db.AssetIDs(ctx, batchID)
	if err != nil {
		t.logger.Warn("asset ids failed", "batch_id", batchID, "err", err)
		return nil
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

func (t *Bot) trustedPoints(ctx context.Context, items []immich.AssetExif, skip map[string]bool) []photoPoint {
	ids := make([]string, 0, len(items))
	for _, a := range items {
		if skip[a.ID] {
			continue
		}
		if a.HasGeo() && !a.TakenAt.IsZero() {
			ids = append(ids, a.ID)
		}
	}
	rows, err := t.db.BotAssets(ctx, ids)
	if err != nil {
		t.logger.Warn("bot assets failed", "err", err)
		return nil
	}

	points := make([]photoPoint, 0, len(ids))
	for _, a := range items {
		if skip[a.ID] || !a.HasGeo() || a.TakenAt.IsZero() {
			continue
		}
		r, byBot := rows[a.ID]
		if !geoTrusted(a, r, byBot) {
			continue
		}
		points = append(points, photoPoint{ID: a.ID, Lat: *a.Lat, Lon: *a.Lon, At: takenAt(a)})
	}
	return points
}
