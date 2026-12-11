package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/exif"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

var errNoAPIKey = errors.New("telegram: immich api key not set")

// local bot api cannot serve files above 2000MB, premium or not
const maxLocalAPIFileSize = 2000 * 1024 * 1024

// counted from the moment the batch lock is taken, files of one album wait in line
const uploadTimeout = 20 * time.Minute

func (t *Bot) handleMedia(ctx context.Context, msg *models.Message) {
	user, ok := t.gate(ctx, msg)
	if !ok {
		return
	}
	l := t.loc(*user)

	items, ok := mediaItems(msg)
	if !ok {
		t.sendText(ctx, msg.Chat.ID, l.T("upload.unsupported"))
		return
	}

	t.logger.Info("media message",
		"photos", len(msg.Photo),
		"video", msg.Video != nil,
		"live_photo", msg.LivePhoto != nil,
		"document", msg.Document != nil,
		"items", len(items))

	for _, item := range items {
		if item.Size > maxLocalAPIFileSize {
			t.sendText(ctx, msg.Chat.ID, l.T("upload.too_large"))
			return
		}
	}

	apiKey, err := t.userAPIKey(*user)
	if err != nil {
		t.sendText(ctx, msg.Chat.ID, l.T("upload.connect_immich"))
		return
	}

	item := items[0]
	if item.IsArchive {
		t.spawn(func(ctx context.Context) { t.processArchive(ctx, msg, *user, item, apiKey) })
		return
	}
	if len(items) > 1 {
		t.spawn(func(ctx context.Context) { t.processLivePair(ctx, msg, *user, items, apiKey) })
		return
	}
	t.spawn(func(ctx context.Context) { t.processMedia(ctx, msg, *user, item, apiKey) })
}

func (t *Bot) processLivePair(ctx context.Context, msg *models.Message, user db.User, items []mediaItem, apiKey string) {
	l := t.loc(user)
	batch, created, unlock, ok := t.beginBatch(ctx, msg, user, items[0])
	if !ok {
		return
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()

	for i := range items {
		t.uploadOne(ctx, l, msg, &batch, items[i], apiKey, created && i == 0)
		t.refreshCard(ctx, l, &batch)
	}

	t.linkLivePhotos(ctx, apiKey, batch.TgID)
	t.finishFile(ctx, l, &batch)
}

func (t *Bot) processMedia(ctx context.Context, msg *models.Message, user db.User, item mediaItem, apiKey string) {
	l := t.loc(user)
	batch, created, unlock, ok := t.beginBatch(ctx, msg, user, item)
	if !ok {
		return
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()

	t.uploadMedia(ctx, l, msg, &batch, item, apiKey, created)
}

func (t *Bot) beginBatch(ctx context.Context, msg *models.Message, user db.User, item mediaItem) (db.Batch, bool, func(), bool) {
	l := t.loc(user)
	batch, created, err := t.ensureBatch(ctx, msg, user, item)
	if err != nil {
		t.logger.Error("ensure batch failed", "tg_id", user.TgID, "err", err)
		t.sendText(ctx, msg.Chat.ID, l.T("upload.batch_create_failed"))
		return db.Batch{}, false, nil, false
	}

	unlock := t.lockBatch(batch.BatchID)

	fresh, ok, err := t.db.BatchByID(ctx, batch.BatchID)
	if err != nil || !ok {
		t.logger.Error("reload batch failed", "batch_id", batch.BatchID, "err", err)
		unlock()
		return db.Batch{}, false, nil, false
	}
	batch = fresh
	if batch.Status == db.BatchDeleted {
		unlock()
		return db.Batch{}, false, nil, false
	}

	exists, err := t.db.AssetExists(ctx, batch.BatchID, item.FileUniqueID)
	if err != nil {
		t.logger.Warn("asset exists check failed", "batch_id", batch.BatchID, "err", err)
	}
	if exists {
		unlock()
		return db.Batch{}, false, nil, false
	}

	if batch.CardMessageID == nil {
		card := t.sendCard(ctx, msg, l.T("upload.card_uploading"))
		if card == nil {
			t.failAsset(ctx, &batch, item, "could not send card")
			t.finishFile(ctx, l, &batch)
			unlock()
			return db.Batch{}, false, nil, false
		}
		id := int64(card.ID)
		batch.CardMessageID = &id
		if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
			b.CardMessageID = &id
			return true
		}); ok {
			batch = fresh
		}
	}

	return batch, created, unlock, true
}

func (t *Bot) uploadMedia(ctx context.Context, l *i18n.Locale, msg *models.Message, batch *db.Batch, item mediaItem, apiKey string, created bool) {
	t.uploadOne(ctx, l, msg, batch, item, apiKey, created)
	t.finishFile(ctx, l, batch)
	t.linkLivePhotos(ctx, apiKey, batch.TgID)
}

func (t *Bot) uploadOne(ctx context.Context, l *i18n.Locale, msg *models.Message, batch *db.Batch, item mediaItem, apiKey string, created bool) bool {
	t.sendChatAction(ctx, batch.ChatID, item.Kind)

	var path string
	if item.LocalPath != "" {
		path = item.LocalPath
	} else {
		t.setStage(batch.BatchID, l.T("upload.stage_download"))
		t.editCard(ctx, *batch)

		p, cleanup, err := t.downloadFile(ctx, item.FileID)
		if err != nil {
			t.failAsset(ctx, batch, item, fmt.Sprintf("download: %v", err))
			return false
		}
		defer cleanup()
		path = p
	}

	if item.LocalPath == "" {
		t.setStage(batch.BatchID, l.T("upload.stage_upload"))
	}
	t.editCard(ctx, *batch)

	exifMeta := t.readExif(ctx, path, item, msg)
	ownGPS := exifMeta.GPS != nil
	ownDate := exifMeta.DateTimeOriginal != nil ||
		exifMeta.CreateDateUTC != nil ||
		exifMeta.NaiveLocal != ""

	if msg != nil && (item.LocalPath == "" || created) {
		t.reloadBatchMeta(ctx, batch)
		var resolved *resolvedMeta
		if created || batch.Lat == nil || batch.DateSource == "message" || batch.DateSource == dateAsImmich {
			r := t.resolveMetadata(ctx, *batch, msg, exifMeta)
			resolved = &r
		}
		// only date, geo and caption belong to the upload, the rest may change from buttons meanwhile
		if fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
			if resolved != nil && (created || b.Lat == nil || b.DateSource == "message" || b.DateSource == dateAsImmich) {
				applyResolved(b, *resolved)
			}
			if msg.Caption != "" && b.SuggestedCaption == nil {
				caption := msg.Caption
				b.SuggestedCaption = &caption
			}
			return true
		}); ok {
			*batch = fresh
		}
	}

	file, err := os.Open(path)
	if err != nil {
		t.failAsset(ctx, batch, item, fmt.Sprintf("open file: %v", err))
		return false
	}

	modifiedAt := time.Now()
	if info, statErr := file.Stat(); statErr == nil {
		modifiedAt = info.ModTime()
	}

	loc := loadZone(batch.Timezone)
	if loc == nil {
		loc = t.cfg.DefaultTimezone
	}
	createdAt := time.Unix(batch.TargetTimestamp, 0).In(loc)

	select {
	case t.uploadSem <- struct{}{}:
	case <-ctx.Done():
		_ = file.Close()
		t.failAsset(ctx, batch, item, "upload cancelled")
		return false
	}
	result, err := t.immich.WithKey(apiKey).UploadAsset(ctx, immich.UploadRequest{
		Filename:   item.FileName,
		MIME:       item.MIME,
		CreatedAt:  createdAt,
		ModifiedAt: modifiedAt,
		File:       file,
	})
	<-t.uploadSem
	_ = file.Close()
	if err != nil {
		t.failAsset(ctx, batch, item, fmt.Sprintf("upload: %v", err))
		return false
	}

	geoOrigin, dateOrigin := assetOrigins(*batch, ownGPS, ownDate)
	geoOrigin, dateOrigin = fileOrigins(geoOrigin, dateOrigin, batch.Lat != nil, result.Duplicate)

	assetID := result.AssetID
	asset := db.BatchAsset{
		BatchID:       batch.BatchID,
		FileUniqueID:  item.FileUniqueID,
		FileID:        item.FileID,
		FileName:      item.FileName,
		MIME:          item.MIME,
		Kind:          item.Kind,
		ImmichAssetID: &assetID,
		IsDuplicate:   result.Duplicate,
		GeoOrigin:     geoOrigin,
		DateOrigin:    dateOrigin,
		Status:        db.AssetOK,
	}
	if err := t.db.SaveAsset(ctx, asset); err != nil {
		t.logger.Error("save asset failed", "batch_id", batch.BatchID, "err", err)
	}

	t.logger.Info("asset uploaded",
		"batch_id", batch.BatchID, "file", item.FileName, "kind", item.Kind,
		"asset_id", assetID, "duplicate", result.Duplicate)

	// the card was deleted while this file was in flight; the asset row is saved first so restore finds it
	if cur, ok, err := t.db.BatchByID(ctx, batch.BatchID); err == nil && ok && cur.Status == db.BatchDeleted {
		if !result.Duplicate {
			if err := t.immich.WithKey(apiKey).DeleteAssets(ctx, []string{assetID}, false); err != nil {
				t.logger.Warn("delete late asset failed", "batch_id", batch.BatchID, "err", err)
			}
		}
		return true
	}

	t.registerLiveAsset(batch.TgID, item.FileName, item.Kind, assetID)

	if result.Duplicate {
		t.adoptDuplicate(ctx, apiKey, batch, assetID, exifMeta)
	} else {
		t.syncNewAsset(ctx, apiKey, batch, assetID, ownGPS, ownDate)
	}

	return true
}

func (t *Bot) syncNewAsset(ctx context.Context, apiKey string, batch *db.Batch, assetID string, ownGPS, ownDate bool) {
	client := t.immich.WithKey(apiKey)

	for attempt := 0; attempt < 3; attempt++ {
		t.reloadBatchMeta(ctx, batch)

		loc := loadZone(batch.Timezone)
		if loc == nil {
			loc = t.cfg.DefaultTimezone
		}
		createdAt := time.Unix(batch.TargetTimestamp, 0).In(loc)
		t.applyAssetMetadata(ctx, apiKey, batch, assetID, createdAt,
			keepOwnGeo(ownGPS, *batch), keepOwnDate(ownDate, *batch))

		if batch.AlbumID != nil {
			if err := client.AddToAlbum(ctx, *batch.AlbumID, []string{assetID}); err != nil {
				t.logger.Warn("add to album failed", "batch_id", batch.BatchID, "err", err)
			}
		}

		applied := *batch
		t.reloadBatchMeta(ctx, batch)
		if batchMetaEqual(applied, *batch) {
			return
		}
	}
}

func (t *Bot) reloadBatchMeta(ctx context.Context, batch *db.Batch) {
	fresh, ok, err := t.db.BatchByID(ctx, batch.BatchID)
	if err != nil || !ok {
		return
	}
	batch.TargetTimestamp = fresh.TargetTimestamp
	batch.Timezone = fresh.Timezone
	batch.DateSource = fresh.DateSource
	batch.NaiveExifLocal = fresh.NaiveExifLocal
	batch.Lat = fresh.Lat
	batch.Lon = fresh.Lon
	batch.GeoKind = fresh.GeoKind
	batch.GeoSender = fresh.GeoSender
	batch.GeoDiff = fresh.GeoDiff
	batch.GeoChain = fresh.GeoChain
	batch.GeoRoot = fresh.GeoRoot
	batch.AppliedDescription = fresh.AppliedDescription
	batch.AlbumID = fresh.AlbumID
	batch.AlbumName = fresh.AlbumName
	batch.ManualDateOverride = fresh.ManualDateOverride
	batch.ManualGeoOverride = fresh.ManualGeoOverride
	batch.GeoConfirmed = fresh.GeoConfirmed
}

func batchMetaEqual(a, b db.Batch) bool {
	return a.TargetTimestamp == b.TargetTimestamp &&
		a.Timezone == b.Timezone &&
		ptrEqual(a.Lat, b.Lat) && ptrEqual(a.Lon, b.Lon) &&
		ptrEqual(a.AppliedDescription, b.AppliedDescription) &&
		ptrEqual(a.AlbumID, b.AlbumID)
}

func ptrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func keepOwnGeo(ownGPS bool, batch db.Batch) bool {
	return ownGPS && !batch.ManualGeoOverride
}

func keepOwnDate(ownDate bool, batch db.Batch) bool {
	return ownDate && !batch.ManualDateOverride
}

func assetOrigins(batch db.Batch, ownGPS, ownDate bool) (geo, date string) {
	geo = db.OriginOther
	if keepOwnGeo(ownGPS, batch) {
		geo = db.OriginExif
	}
	date = db.OriginOther
	if keepOwnDate(ownDate, batch) {
		date = db.OriginExif
	}
	return geo, date
}

func fileOrigins(geoOrigin, dateOrigin string, batchHasGeo, duplicate bool) (string, string) {
	if geoOrigin != db.OriginExif && !batchHasGeo {
		geoOrigin = ""
	}
	if duplicate {
		if geoOrigin != db.OriginExif {
			geoOrigin = ""
		}
		if dateOrigin != db.OriginExif {
			dateOrigin = ""
		}
	}
	return geoOrigin, dateOrigin
}

func (t *Bot) applyAssetMetadata(ctx context.Context, apiKey string, batch *db.Batch, assetID string, createdAt time.Time, skipGeo, skipDate bool) {
	patch := immich.AssetPatch{IDs: []string{assetID}}
	if !skipDate {
		patch.DateTimeOriginal = &createdAt
	}
	if !skipGeo && batch.Lat != nil && batch.Lon != nil {
		patch.Latitude = batch.Lat
		patch.Longitude = batch.Lon
	}
	if batch.AppliedDescription != nil {
		patch.Description = batch.AppliedDescription
	}

	if err := t.immich.WithKey(apiKey).UpdateAssets(ctx, patch); err != nil {
		t.logger.Warn("update asset metadata failed", "asset_id", assetID, "err", err)
	}
}

func (t *Bot) finishFile(ctx context.Context, l *i18n.Locale, batch *db.Batch) {
	ctx, cancel := detached(ctx)
	defer cancel()

	if err := t.db.RefreshCounters(ctx, batch.BatchID); err != nil {
		t.logger.Warn("refresh counters failed", "batch_id", batch.BatchID, "err", err)
	}

	t.showImmichValues(ctx, batch)

	hasAssets, hasErr := t.db.HasSuccessfulAssets(ctx, batch.BatchID)
	fresh, ok := t.updateBatch(ctx, batch.BatchID, func(b *db.Batch) bool {
		b.LastActivityAt = time.Now().Unix()
		if b.MediaGroupID == nil && b.Status != db.BatchDeleted && hasErr == nil {
			b.Status = db.BatchFailed
			if hasAssets {
				b.Status = db.BatchCompleted
			}
		}
		return true
	})
	if !ok {
		return
	}

	*batch = fresh
	t.setStage(batch.BatchID, "")
	t.editCard(ctx, *batch)

	if batch.MediaGroupID != nil {
		t.scheduleClose(batch.BatchID, t.cfg.BatchWindow)
	}
}

func (t *Bot) failAsset(ctx context.Context, batch *db.Batch, item mediaItem, reason string) {
	t.logger.Warn("media processing failed",
		"batch_id", batch.BatchID, "file_unique_id", item.FileUniqueID, "err", reason)

	errText := reason
	if len(errText) > 300 {
		errText = errText[:300]
	}

	ctx, cancel := detached(ctx)
	defer cancel()

	if err := t.db.SaveAsset(ctx, db.BatchAsset{
		BatchID:      batch.BatchID,
		FileUniqueID: item.FileUniqueID,
		FileID:       item.FileID,
		FileName:     item.FileName,
		MIME:         item.MIME,
		Kind:         item.Kind,
		Status:       db.AssetFailed,
		Error:        &errText,
	}); err != nil {
		t.logger.Error("save failed asset failed", "batch_id", batch.BatchID, "err", err)
	}
}

func (t *Bot) ensureBatch(ctx context.Context, msg *models.Message, user db.User, item mediaItem) (db.Batch, bool, error) {
	senderID, senderName, _ := forwardInfo(msg.ForwardOrigin)

	batch := db.Batch{
		TgID:              user.TgID,
		ChatID:            msg.Chat.ID,
		ForwardSenderTgID: senderID,
		TargetTimestamp:   int64(msg.Date),
		SourceSentAt:      int64(msg.Date),
		Timezone:          t.cfg.DefaultTimezone.String(),
		DateSource:        "message",
		Status:            db.BatchCollecting,
		LastActivityAt:    time.Now().Unix(),
	}
	if senderName != "" {
		batch.ForwardSenderName = &senderName
	}
	if msg.MediaGroupID != "" {
		groupID := msg.MediaGroupID
		batch.MediaGroupID = &groupID
	} else if item.IsArchive {
		batch.Status = db.BatchCollecting
	} else {
		batch.Status = db.BatchCompleted
	}
	if msg.Caption != "" {
		caption := msg.Caption
		batch.SuggestedCaption = &caption
	}
	// set on insert: album parts race for the lock, and only one of them creates the row
	if periodAlbumActive(user, time.Now()) {
		albumID, albumName := user.PeriodAlbumID, user.PeriodAlbumName
		batch.AlbumID = &albumID
		batch.AlbumName = &albumName
	}

	return t.db.CreateBatchIfAbsent(ctx, batch)
}

func (t *Bot) userAPIKey(user db.User) (string, error) {
	if user.ImmichAPIKeyEnc == "" {
		return "", errNoAPIKey
	}
	key, err := t.cipher.Decrypt(user.ImmichAPIKeyEnc)
	if err != nil {
		return "", fmt.Errorf("telegram: decrypt api key: %w", err)
	}
	if key == "" {
		return "", errNoAPIKey
	}
	return key, nil
}

func (t *Bot) readExif(ctx context.Context, path string, item mediaItem, msg *models.Message) exif.Metadata {
	// tg strips exif from compressed photos; on retry msg is gone, so just read and see
	if msg != nil && item.Kind == db.AssetPhoto && msg.Document == nil {
		return exif.Metadata{}
	}

	meta, err := exif.Read(ctx, path)
	if err != nil {
		t.logger.Debug("exif read failed", "file", item.FileName, "err", err)
		return exif.Metadata{}
	}
	return meta
}

func (t *Bot) sendChatAction(ctx context.Context, chatID any, kind string) {
	action := models.ChatActionUploadPhoto
	switch kind {
	case db.AssetVideo:
		action = models.ChatActionUploadVideo
	case kindArchive:
		action = models.ChatActionUploadDocument
	}
	if _, err := t.api.SendChatAction(ctx, &bot.SendChatActionParams{
		ChatID: chatID,
		Action: action,
	}); err != nil {
		t.logger.Debug("send chat action failed", "err", err)
	}
}

func applyResolved(batch *db.Batch, resolved resolvedMeta) {
	if !batch.ManualDateOverride && (batch.DateSource != dateDup || resolved.DateSource == "exif") {
		batch.TargetTimestamp = resolved.TargetTimestamp
		batch.Timezone = resolved.Timezone
		batch.DateSource = resolved.DateSource
		batch.NaiveExifLocal = resolved.NaiveExifLocal
	}
	// a duplicate edited in immich holds the place until a file brings its own exif
	if !batch.ManualGeoOverride && !batch.GeoConfirmed && (batch.GeoKind != geoKindDup || resolved.GeoKind == geoKindExif) {
		batch.Lat = resolved.Lat
		batch.Lon = resolved.Lon
		batch.GeoChain = resolved.GeoChain
		batch.GeoRoot = resolved.GeoRoot
		batch.GeoKind = resolved.GeoKind
		batch.GeoSender = resolved.GeoSender
		batch.GeoDiff = resolved.GeoDiff
	}
}
