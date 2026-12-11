package telegram

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/archives"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geocoder"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

type batchRuntime struct {
	used time.Time

	mu       sync.Mutex
	saveMu   sync.Mutex
	editMu   sync.Mutex
	lastEdit time.Time

	stageMu sync.Mutex
	stage   string

	geoSync    sync.Mutex
	geoOptions []geocoder.Place
	regeo      []geoResult
	geoCancel  context.CancelFunc
	geoToken   uint64

	archMu    sync.Mutex
	archFiles int
	archBytes int64
	archName  string
}

type liveEntry struct {
	PhotoID string
	VideoID string
	At      time.Time
}

const livePairTTL = 15 * time.Minute

type livePair struct {
	Base    string
	PhotoID string
	VideoID string
}

func (t *Bot) beginGeoSearch(parent context.Context, batchID int64) (context.Context, context.CancelFunc, uint64) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)

	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	previous := rt.geoCancel
	rt.geoToken++
	token := rt.geoToken
	rt.geoCancel = cancel
	rt.geoSync.Unlock()

	if previous != nil {
		previous()
	}
	return ctx, cancel, token
}

func (t *Bot) finishGeoSearch(batchID int64, token uint64) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	if rt.geoToken == token {
		rt.geoCancel = nil
	}
	rt.geoSync.Unlock()
}

func (t *Bot) cancelGeoSearch(batchID int64) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	cancel := rt.geoCancel
	rt.geoCancel = nil
	rt.geoSync.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (t *Bot) setGeoOptions(batchID int64, options []geocoder.Place) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	rt.geoOptions = options
	rt.geoSync.Unlock()
}

func (t *Bot) geoOption(batchID int64, index int) (geocoder.Place, bool) {
	rt := t.runtime(batchID)
	rt.geoSync.Lock()
	defer rt.geoSync.Unlock()
	if index < 0 || index >= len(rt.geoOptions) {
		return geocoder.Place{}, false
	}
	return rt.geoOptions[index], true
}

func (t *Bot) setStage(batchID int64, stage string) {
	rt := t.runtime(batchID)
	rt.stageMu.Lock()
	rt.stage = stage
	rt.stageMu.Unlock()
}

func (t *Bot) stageOf(batchID int64) string {
	rt := t.runtime(batchID)
	rt.stageMu.Lock()
	defer rt.stageMu.Unlock()
	return rt.stage
}

func (t *Bot) setArchiveProgress(batchID int64, p archives.Progress) {
	rt := t.runtime(batchID)
	rt.archMu.Lock()
	rt.archFiles = p.Files
	rt.archBytes = p.Bytes
	rt.archName = p.Current
	rt.archMu.Unlock()
}

func (t *Bot) archiveProgress(batchID int64) (files int, bytes int64, name string) {
	rt := t.runtime(batchID)
	rt.archMu.Lock()
	defer rt.archMu.Unlock()
	return rt.archFiles, rt.archBytes, rt.archName
}

func (t *Bot) registerLiveAsset(tgID int64, name, kind, assetID string) {
	base := liveBase(name)
	if base == "" || assetID == "" {
		return
	}
	key := strconv.FormatInt(tgID, 10) + ":" + base

	t.liveMu.Lock()
	defer t.liveMu.Unlock()

	if t.liveSeen == nil {
		t.liveSeen = make(map[string]liveEntry)
	}
	purgeLiveSeen(t.liveSeen)

	e := t.liveSeen[key]
	if kind == db.AssetPhoto {
		e.PhotoID = assetID
	} else {
		e.VideoID = assetID
	}
	e.At = time.Now()
	t.liveSeen[key] = e

	t.logger.Debug("live photo part registered",
		"key", key, "kind", kind, "asset_id", assetID)
}

func (t *Bot) linkLivePhotos(ctx context.Context, apiKey string, tgID int64) {
	prefix := strconv.FormatInt(tgID, 10) + ":"

	t.liveMu.Lock()
	purgeLiveSeen(t.liveSeen)
	pairs := readyLivePairs(t.liveSeen)
	t.liveMu.Unlock()

	client := t.immich.WithKey(apiKey)
	for _, p := range pairs {
		if !strings.HasPrefix(p.Base, prefix) {
			continue
		}
		if err := client.LinkLivePhoto(ctx, p.PhotoID, p.VideoID); err != nil {
			t.logger.Warn("link live photo failed",
				"key", p.Base, "photo_id", p.PhotoID, "err", err)
			continue
		}
		t.liveMu.Lock()
		delete(t.liveSeen, p.Base)
		t.liveMu.Unlock()
		t.logger.Info("live photo linked",
			"key", p.Base, "photo_id", p.PhotoID, "video_id", p.VideoID)
	}
}

func readyLivePairs(seen map[string]liveEntry) []livePair {
	if len(seen) == 0 {
		return nil
	}

	pairs := make([]livePair, 0, len(seen))
	for key, e := range seen {
		if e.PhotoID == "" || e.VideoID == "" {
			continue
		}
		pairs = append(pairs, livePair{Base: key, PhotoID: e.PhotoID, VideoID: e.VideoID})
	}
	return pairs
}

func purgeLiveSeen(seen map[string]liveEntry) {
	now := time.Now()
	for key, e := range seen {
		if now.Sub(e.At) > livePairTTL {
			delete(seen, key)
		}
	}
}

func liveBase(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}

	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".heic", ".heif", ".jpg", ".jpeg", ".png", ".webp", ".mov", ".mp4":
	default:
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
}

func (t *Bot) runtime(batchID int64) *batchRuntime {
	t.runtimesMu.Lock()
	defer t.runtimesMu.Unlock()

	rt, ok := t.runtimes[batchID]
	if !ok {
		rt = &batchRuntime{}
		t.runtimes[batchID] = rt
	}
	rt.used = time.Now()
	return rt
}

const runtimeIdle = 6 * time.Hour

// runtime() hands out pointers under runtimesMu, so an idle entry with free locks has no other holder
func (t *Bot) purgeRuntimes() {
	t.runtimesMu.Lock()
	defer t.runtimesMu.Unlock()

	cutoff := time.Now().Add(-runtimeIdle)
	for id, rt := range t.runtimes {
		if rt.used.After(cutoff) {
			continue
		}
		if _, pending := t.timers[id]; pending {
			continue
		}
		if !rt.mu.TryLock() {
			continue
		}
		if rt.saveMu.TryLock() {
			if rt.editMu.TryLock() {
				delete(t.runtimes, id)
				rt.editMu.Unlock()
			}
			rt.saveMu.Unlock()
		}
		rt.mu.Unlock()
	}
}

func (t *Bot) lockBatch(batchID int64) func() {
	rt := t.runtime(batchID)
	rt.mu.Lock()
	return rt.mu.Unlock
}

// mu is held for the whole upload, so writers use saveMu and always start from the db row
func (t *Bot) updateBatch(ctx context.Context, batchID int64, fn func(b *db.Batch) bool) (db.Batch, bool) {
	ctx, cancel := detached(ctx)
	defer cancel()

	rt := t.runtime(batchID)
	rt.saveMu.Lock()
	defer rt.saveMu.Unlock()

	b, ok, err := t.db.BatchByID(ctx, batchID)
	if err != nil || !ok {
		t.logger.Warn("load batch failed", "batch_id", batchID, "err", err)
		return db.Batch{}, false
	}
	if !fn(&b) {
		return b, true
	}
	if err := t.db.SaveBatch(ctx, b); err != nil {
		t.logger.Warn("save batch failed", "batch_id", batchID, "err", err)
		return b, false
	}
	return b, true
}

// db writes after a failed upload must land even when the upload ctx is gone
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

func (t *Bot) scheduleClose(batchID int64, delay time.Duration) {
	if delay <= 0 {
		delay = time.Second
	}

	t.runtimesMu.Lock()
	if old, ok := t.timers[batchID]; ok {
		old.Stop()
	}
	t.timers[batchID] = time.AfterFunc(delay, func() {
		t.spawn(func(ctx context.Context) { t.closeBatch(ctx, batchID) })
	})
	t.runtimesMu.Unlock()
}

func (t *Bot) stopTimers() {
	t.runtimesMu.Lock()
	for id, timer := range t.timers {
		timer.Stop()
		delete(t.timers, id)
	}
	t.runtimesMu.Unlock()
}

func (t *Bot) closeBatch(ctx context.Context, batchID int64) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	unlock := t.lockBatch(batchID)
	defer unlock()
	defer func() {
		t.runtimesMu.Lock()
		delete(t.timers, batchID)
		t.runtimesMu.Unlock()
	}()

	hasAssets, err := t.db.HasSuccessfulAssets(ctx, batchID)
	if err != nil {
		t.logger.Error("close batch: counters failed", "batch_id", batchID, "err", err)
	}

	closed := false
	batch, ok := t.updateBatch(ctx, batchID, func(b *db.Batch) bool {
		if b.Status != db.BatchCollecting {
			return false
		}
		b.Status = db.BatchCompleted
		if !hasAssets {
			b.Status = db.BatchFailed
		}
		b.LastActivityAt = time.Now().Unix()
		closed = true
		return true
	})
	if !ok || !closed {
		return
	}

	t.editCard(ctx, batch)
}

func (t *Bot) editCard(ctx context.Context, batch db.Batch) {
	provider := maps.Default
	var user db.User
	if loaded, ok, err := t.db.User(ctx, batch.TgID); err == nil && ok {
		user = loaded
		if user.MapProvider != "" {
			provider = user.MapProvider
		}
	}
	l := t.loc(user)
	place := t.placeFor(ctx, user, batch)
	text := cardText(l, batch, t.cfg.ImmichPublicURL, provider, t.stageOf(batch.BatchID), place)
	retryable := 0
	if batch.FailedCount > 0 {
		n, err := t.db.RetryableCount(ctx, batch.BatchID)
		if err != nil {
			t.logger.Warn("retryable count failed", "batch_id", batch.BatchID, "err", err)
		}
		retryable = n
	}
	t.editCardMessage(ctx, batch, text, cardKeyboard(l, batch, user, retryable, time.Now()))
}

func (t *Bot) editCardMessage(ctx context.Context, batch db.Batch, text string, markup models.ReplyMarkup) {
	if batch.CardMessageID == nil {
		return
	}

	rt := t.runtime(batch.BatchID)
	rt.editMu.Lock()
	defer rt.editMu.Unlock()

	if !rt.lastEdit.IsZero() {
		if wait := 1500*time.Millisecond - time.Since(rt.lastEdit); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}
	rt.lastEdit = time.Now()

	_, err := t.api.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      batch.ChatID,
		MessageID:   int(*batch.CardMessageID),
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: markup,

		LinkPreviewOptions: noLinkPreview(),
	})
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "not modified") {
		t.logger.Warn("edit card failed", "batch_id", batch.BatchID, "err", err)
	}
}

func (t *Bot) restoreBatches(ctx context.Context) {
	batches, err := t.db.CollectingBatches(ctx)
	if err != nil {
		t.logger.Error("restore batches failed", "err", err)
		return
	}

	now := time.Now()
	for _, batch := range batches {
		elapsed := now.Sub(time.Unix(batch.LastActivityAt, 0))
		remaining := t.cfg.BatchWindow - elapsed
		if remaining <= 0 {
			id := batch.BatchID
			t.spawn(func(ctx context.Context) { t.closeBatch(ctx, id) })
			continue
		}
		t.scheduleClose(batch.BatchID, remaining)
	}

	if len(batches) > 0 {
		t.logger.Info("collecting batches restored", "count", len(batches))
	}
}

func (t *Bot) sendMap(ctx context.Context, batch *db.Batch) {
	if batch.Lat == nil || batch.Lon == nil || batch.MapMessageID != nil {
		return
	}

	msg, err := t.api.SendLocation(ctx, &bot.SendLocationParams{
		ChatID:    batch.ChatID,
		Latitude:  *batch.Lat,
		Longitude: *batch.Lon,
	})
	if err != nil {
		t.logger.Warn("send map failed", "batch_id", batch.BatchID, "err", err)
		return
	}

	id := int64(msg.ID)
	batch.MapMessageID = &id
	t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.MapMessageID = &id
		return true
	})
}

type placeEntry struct {
	name string
	at   time.Time
}

const (
	placeOKTTL   = 24 * time.Hour
	placeFailTTL = 10 * time.Minute
)

func (t *Bot) placeFor(ctx context.Context, user db.User, batch db.Batch) string {
	if batch.Lat == nil || batch.Lon == nil {
		return ""
	}
	lang := t.loc(user).Code
	key := fmt.Sprintf("%d:%s:%.4f,%.4f", user.TgID, lang, *batch.Lat, *batch.Lon)

	t.placesMu.Lock()
	entry, ok := t.places[key]
	t.placesMu.Unlock()
	if ok {
		ttl := placeOKTTL
		if entry.name == "" {
			ttl = placeFailTTL
		}
		if time.Since(entry.at) < ttl {
			return entry.name
		}
	}

	apiKey, err := t.userAPIKey(user)
	if err != nil {
		return ""
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	name, err := t.geocoder.Reverse(lookupCtx, apiKey, lang, *batch.Lat, *batch.Lon)
	if err != nil {
		t.logger.Debug("reverse geocode failed", "err", err)
		name = ""
	}

	t.placesMu.Lock()
	if len(t.places) > 500 {
		t.places = make(map[string]placeEntry)
	}
	t.places[key] = placeEntry{name: name, at: time.Now()}
	t.placesMu.Unlock()
	return name
}
