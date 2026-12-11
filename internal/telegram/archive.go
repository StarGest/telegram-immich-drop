package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/archives"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

const archiveTimeout = 2 * time.Hour

func (t *Bot) processArchive(ctx context.Context, msg *models.Message, user db.User, item mediaItem, apiKey string) {
	l := t.loc(user)
	batch, created, unlock, ok := t.beginBatch(ctx, msg, user, item)
	if !ok {
		return
	}
	defer unlock()

	ctx, cancel := context.WithTimeout(ctx, archiveTimeout)
	defer cancel()

	t.uploadArchive(ctx, l, msg, &batch, item, apiKey, created)
	t.finishFile(ctx, l, &batch)
}

// msg is nil on retry, the archive is fetched again by its file_id
func (t *Bot) uploadArchive(ctx context.Context, l *i18n.Locale, msg *models.Message, batch *db.Batch, item mediaItem, apiKey string, created bool) {
	t.setStage(batch.BatchID, l.T("archive.stage_download"))
	t.editCard(ctx, *batch)

	archivePath, cleanupArchive, err := t.downloadFile(ctx, item.FileID)
	if err != nil {
		t.failAsset(ctx, batch, item, fmt.Sprintf("download archive: %v", err))
		return
	}
	defer cleanupArchive()

	dir, err := t.archiveTempDir()
	if err != nil {
		t.failAsset(ctx, batch, item, fmt.Sprintf("temp dir: %v", err))
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	start := time.Now()
	t.setStage(batch.BatchID, l.T("archive.stage_extracting"))
	t.editCard(ctx, *batch)

	tickCtx, stopTick := context.WithCancel(ctx)
	tickDone := make(chan struct{})
	go func() {
		defer close(tickDone)
		t.tickArchiveCard(tickCtx, l, batch.BatchID, start)
	}()

	entries, err := archives.Extract(ctx, archivePath, item.ArchiveFormat, archives.Options{
		Dir: dir,
		Accept: func(name string) bool {
			_, _, ok := archiveMediaKind(name)
			return ok
		},
		Progress: func(p archives.Progress) {
			t.setArchiveProgress(batch.BatchID, p)
		},
	})

	stopTick()
	<-tickDone

	if err != nil {
		reason := fmt.Sprintf("extract: %v", err)
		if errors.Is(err, archives.ErrLimitExceeded) {
			reason = err.Error()
		}
		t.failAsset(ctx, batch, item, reason)
		return
	}

	if len(entries) == 0 {
		t.sendText(ctx, batch.ChatID, l.T("archive.empty"))
		t.failAsset(ctx, batch, item, "archive has no photos or videos")
		return
	}

	// a retried archive is unpacked now, its failed row must not keep the retry button alive
	if err := t.db.DeleteAsset(ctx, batch.BatchID, item.FileUniqueID); err != nil {
		t.logger.Warn("drop archive row failed", "batch_id", batch.BatchID, "err", err)
	}

	total := len(entries)
	for i, entry := range entries {
		kind, mime, ok := archiveMediaKind(entry.Base)
		if !ok {
			continue
		}

		t.setStage(batch.BatchID, l.T("archive.stage_uploading", i+1, total, esc(entry.Base)))
		t.editCard(ctx, *batch)

		child := mediaItem{
			FileUniqueID: fmt.Sprintf("%s/%d/%s", item.FileUniqueID, i, entry.Name),
			FileName:     entry.Base,
			MIME:         mime,
			Kind:         kind,
			Size:         entry.Size,
			LocalPath:    entry.Path,
		}
		if done, err := t.db.AssetUploaded(ctx, batch.BatchID, child.FileUniqueID); err == nil && done {
			continue
		}
		t.uploadOne(ctx, l, msg, batch, child, apiKey, created && i == 0)

		t.refreshCard(ctx, l, batch)
	}

	t.linkLivePhotos(ctx, apiKey, batch.TgID)
}

func archiveMediaKind(name string) (kind, mime string, ok bool) {
	base := strings.ReplaceAll(name, `\`, "/")
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}

	known, found := extMIME[strings.ToLower(filepath.Ext(base))]
	if !found {
		return "", "", false
	}
	return known.kind, known.mime, true
}

func (t *Bot) archiveTempDir() (string, error) {
	base := filepath.Join(filepath.Dir(t.cfg.DBPath), "tmp")
	if err := os.MkdirAll(base, 0o750); err != nil {
		base = ""
	}
	return os.MkdirTemp(base, "archive-*")
}

func (t *Bot) tickArchiveCard(ctx context.Context, l *i18n.Locale, batchID int64, start time.Time) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fresh, ok, err := t.db.BatchByID(ctx, batchID)
			if err != nil || !ok || fresh.Status != db.BatchCollecting {
				return
			}
			t.setStage(batchID, t.archiveStage(l, batchID, start))
			t.editCard(ctx, fresh)
		}
	}
}

func (t *Bot) archiveStage(l *i18n.Locale, batchID int64, start time.Time) string {
	files, bytes, name := t.archiveProgress(batchID)

	parts := []string{l.T("archive.stage_extracting_clock", clockShort(time.Since(start)))}
	if files > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", files, l.Plural("card.file_plural", files)))
	}
	if bytes > 0 {
		parts = append(parts, humanBytes(l, bytes))
	}
	if name != "" {
		parts = append(parts, "<code>"+esc(truncateRunes(filepath.Base(name), 24))+"</code>")
	}
	return strings.Join(parts, " · ")
}

func clockShort(d time.Duration) string {
	d = d.Truncate(time.Second)
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func humanBytes(l *i18n.Locale, n int64) string {
	const unit = 1024
	if n < unit {
		return l.T("archive.unit_bytes", n)
	}

	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}

	units := []string{l.T("archive.unit_kb"), l.T("archive.unit_mb"), l.T("archive.unit_gb"), l.T("archive.unit_tb"), l.T("archive.unit_pb")}
	if exp >= len(units) {
		exp = len(units) - 1
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), units[exp])
}

func (t *Bot) refreshCard(ctx context.Context, l *i18n.Locale, batch *db.Batch) {
	if err := t.db.RefreshCounters(ctx, batch.BatchID); err != nil {
		t.logger.Warn("refresh counters failed", "batch_id", batch.BatchID, "err", err)
		return
	}

	fresh, ok, err := t.db.BatchByID(ctx, batch.BatchID)
	if err != nil || !ok {
		return
	}
	*batch = fresh
	t.editCard(ctx, *batch)
}
