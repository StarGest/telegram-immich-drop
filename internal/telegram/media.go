package telegram

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/archives"
	"github.com/StarGest/telegram-immich-drop/internal/db"
)

type mediaItem struct {
	FileID       string
	FileUniqueID string
	Kind         string
	FileName     string
	MIME         string
	Size         int64

	LocalPath     string
	IsArchive     bool
	ArchiveFormat archives.Format
}

func extractLivePhoto(msg *models.Message) ([]mediaItem, bool) {
	live := msg.LivePhoto
	if live == nil || live.FileID == "" {
		return nil, false
	}

	var photo *models.PhotoSize
	if len(live.Photo) > 0 {
		p := live.Photo[len(live.Photo)-1]
		photo = &p
	} else if len(msg.Photo) > 0 {
		p := msg.Photo[len(msg.Photo)-1]
		photo = &p
	}
	if photo == nil {
		return nil, false
	}

	base := "live_" + live.FileUniqueID
	return []mediaItem{
		{
			FileID:       photo.FileID,
			FileUniqueID: photo.FileUniqueID,
			Kind:         db.AssetPhoto,
			FileName:     base + ".jpg",
			MIME:         "image/jpeg",
			Size:         int64(photo.FileSize),
		},
		{
			FileID:       live.FileID,
			FileUniqueID: live.FileUniqueID,
			Kind:         db.AssetVideo,
			FileName:     base + livePhotoVideoExt(live.MimeType),
			MIME:         defaultMIME(live.MimeType, "video/quicktime"),
			Size:         int64(live.FileSize),
		},
	}, true
}

func livePhotoVideoExt(mime string) string {
	switch strings.ToLower(mime) {
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	default:
		return ".mov"
	}
}

func mediaItems(msg *models.Message) ([]mediaItem, bool) {
	if items, ok := extractLivePhoto(msg); ok {
		return items, true
	}
	item, ok := extractMedia(msg)
	if !ok {
		return nil, false
	}
	return []mediaItem{item}, true
}

func extractMedia(msg *models.Message) (mediaItem, bool) {
	switch {
	case len(msg.Photo) > 0:
		photo := msg.Photo[len(msg.Photo)-1]
		return mediaItem{
			FileID:       photo.FileID,
			FileUniqueID: photo.FileUniqueID,
			Kind:         db.AssetPhoto,
			FileName:     "photo_" + photo.FileUniqueID + ".jpg",
			MIME:         "image/jpeg",
			Size:         int64(photo.FileSize),
		}, true

	case msg.Video != nil:
		v := msg.Video
		name := v.FileName
		if name == "" {
			name = "video_" + v.FileUniqueID + ".mp4"
		}
		return mediaItem{
			FileID:       v.FileID,
			FileUniqueID: v.FileUniqueID,
			Kind:         db.AssetVideo,
			FileName:     name,
			MIME:         defaultMIME(v.MimeType, "video/mp4"),
			Size:         v.FileSize,
		}, true

	case msg.VideoNote != nil:
		v := msg.VideoNote
		return mediaItem{
			FileID:       v.FileID,
			FileUniqueID: v.FileUniqueID,
			Kind:         db.AssetVideo,
			FileName:     "video_note_" + v.FileUniqueID + ".mp4",
			MIME:         "video/mp4",
			Size:         int64(v.FileSize),
		}, true

	case msg.Animation != nil:
		a := msg.Animation
		name := a.FileName
		if name == "" {
			name = "animation_" + a.FileUniqueID + ".mp4"
		}
		return mediaItem{
			FileID:       a.FileID,
			FileUniqueID: a.FileUniqueID,
			Kind:         db.AssetVideo,
			FileName:     name,
			MIME:         defaultMIME(a.MimeType, "video/mp4"),
			Size:         a.FileSize,
		}, true

	case msg.Document != nil:
		d := msg.Document
		mime := strings.ToLower(d.MimeType)
		name := d.FileName
		if name == "" {
			name = "document_" + d.FileUniqueID
		}

		if format, ok := archives.Detect(name, mime); ok {
			return mediaItem{
				FileID:        d.FileID,
				FileUniqueID:  d.FileUniqueID,
				Kind:          kindArchive,
				FileName:      name,
				MIME:          defaultMIME(mime, "application/octet-stream"),
				Size:          d.FileSize,
				IsArchive:     true,
				ArchiveFormat: format,
			}, true
		}

		kind, mime, ok := documentKind(name, mime)
		if !ok {
			return mediaItem{}, false
		}
		return mediaItem{
			FileID:       d.FileID,
			FileUniqueID: d.FileUniqueID,
			Kind:         kind,
			FileName:     name,
			MIME:         mime,
			Size:         d.FileSize,
		}, true
	}

	return mediaItem{}, false
}

func defaultMIME(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return strings.ToLower(value)
}

const kindArchive = "archive"

// never delete outside the bot api volume
const telegramFilesRoot = "/var/lib/telegram-bot-api"

func (t *Bot) downloadFile(ctx context.Context, fileID string) (string, func(), error) {
	file, err := t.api.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if err != nil {
		return "", nil, fmt.Errorf("telegram: getFile: %w", err)
	}
	if file.FilePath == "" {
		return "", nil, fmt.Errorf("telegram: empty file path")
	}

	if filepath.IsAbs(file.FilePath) {
		path := filepath.Clean(file.FilePath)
		return path, func() { t.safeDeleteFile(path) }, nil
	}

	tmpDir := filepath.Join(filepath.Dir(t.cfg.DBPath), "tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		tmpDir = ""
	}
	tmp, err := os.CreateTemp(tmpDir, "tg-media-*")
	if err != nil {
		return "", nil, fmt.Errorf("telegram: temp file: %w", err)
	}
	path := tmp.Name()
	cleanup := func() {
		_ = os.Remove(path)
	}

	url := strings.TrimRight(t.cfg.TelegramAPIURL, "/") + "/file/bot" + t.cfg.BotToken + "/" + file.FilePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", nil, fmt.Errorf("telegram: download request: %w", stripURL(err))
	}

	resp, err := t.downloadClient.Do(req)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", nil, fmt.Errorf("telegram: download: %w", stripURL(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		_ = tmp.Close()
		cleanup()
		return "", nil, fmt.Errorf("telegram: download status %d", resp.StatusCode)
	}

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", nil, fmt.Errorf("telegram: save file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("telegram: close file: %w", err)
	}

	return path, cleanup, nil
}

func (t *Bot) safeDeleteFile(path string) {
	clean := filepath.Clean(path)

	if withinDir(clean, telegramFilesRoot) || withinDir(clean, os.TempDir()) {
		if err := os.Remove(clean); err != nil && !os.IsNotExist(err) {
			t.logger.Warn("remove media file failed", "path", clean, "err", err)
		}
		return
	}
	t.logger.Warn("refusing to remove file outside allowed roots", "path", clean)
}

func withinDir(path, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
