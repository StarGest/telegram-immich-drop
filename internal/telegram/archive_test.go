package telegram

import (
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/archives"
	"github.com/StarGest/telegram-immich-drop/internal/db"
)

func TestExtractMediaArchive(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		mime   string
		format archives.Format
	}{
		{"photos.zip", "photos.zip", "application/zip", archives.Zip},
		{"backup.tar.gz", "backup.tar.gz", "application/gzip", archives.TarGz},
		{"photos.rar", "photos.rar", "application/vnd.rar", archives.Rar},
		{"photos.7z", "photos.7z", "application/x-7z-compressed", archives.SevenZip},
	}

	for _, c := range cases {
		msg := &models.Message{Document: &models.Document{
			FileID:       "file-id",
			FileUniqueID: "unique-id",
			FileName:     c.file,
			MimeType:     c.mime,
		}}
		item, ok := extractMedia(msg)
		if !ok {
			t.Fatalf("%s: not detected", c.name)
		}
		if !item.IsArchive {
			t.Fatalf("%s: IsArchive = false", c.name)
		}
		if item.ArchiveFormat != c.format {
			t.Errorf("%s: format = %q, want %q", c.name, item.ArchiveFormat, c.format)
		}
	}
}

func TestExtractMediaOrdinaryDocument(t *testing.T) {
	msg := &models.Message{Document: &models.Document{
		FileID:       "file-id",
		FileUniqueID: "unique-id",
		FileName:     "photo.jpg",
		MimeType:     "image/jpeg",
	}}
	item, ok := extractMedia(msg)
	if !ok || item.IsArchive {
		t.Fatalf("photo.jpg: ok=%v IsArchive=%v", ok, item.IsArchive)
	}
	if item.Kind != db.AssetPhoto {
		t.Errorf("kind = %q, want photo", item.Kind)
	}
}

func TestExtractLivePhoto(t *testing.T) {
	msg := &models.Message{
		Photo: []models.PhotoSize{{FileID: "still", FileUniqueID: "still-uid", FileSize: 100}},
		LivePhoto: &models.LivePhoto{
			Photo:        []models.PhotoSize{{FileID: "live-still", FileUniqueID: "live-still-uid", FileSize: 200}},
			FileID:       "live-video",
			FileUniqueID: "live-video-uid",
			MimeType:     "video/quicktime",
			FileSize:     300,
		},
	}

	items, ok := mediaItems(msg)
	if !ok || len(items) != 2 {
		t.Fatalf("mediaItems = %d items, ok=%v", len(items), ok)
	}

	photo, video := items[0], items[1]
	if photo.Kind != db.AssetPhoto || video.Kind != db.AssetVideo {
		t.Errorf("kinds = %q, %q", photo.Kind, video.Kind)
	}
	if photo.FileID != "live-still" || video.FileID != "live-video" {
		t.Errorf("file ids = %q, %q", photo.FileID, video.FileID)
	}
	if liveBase(photo.FileName) != liveBase(video.FileName) || liveBase(photo.FileName) == "" {
		t.Errorf("names do not pair: %q, %q", photo.FileName, video.FileName)
	}
	if video.FileName[len(video.FileName)-4:] != ".mov" {
		t.Errorf("video name = %q, want .mov", video.FileName)
	}

	if _, ok := mediaItems(&models.Message{LivePhoto: &models.LivePhoto{}}); ok {
		t.Error("live photo without video accepted")
	}
}

func TestArchiveMediaKind(t *testing.T) {
	cases := []struct {
		name string
		kind string
		mime string
		ok   bool
	}{
		{"photos/IMG_1.jpg", db.AssetPhoto, "image/jpeg", true},
		{"photos/IMG_1.JPEG", db.AssetPhoto, "image/jpeg", true},
		{"clip.mp4", db.AssetVideo, "video/mp4", true},
		{"IMG.HEIC", db.AssetPhoto, "image/heic", true},
		{"notes.txt", "", "", false},
		{"nested.zip", "", "", false},
		{"README", "", "", false},
		{"dir/file", "", "", false},
	}

	for _, c := range cases {
		kind, mime, ok := archiveMediaKind(c.name)
		if ok != c.ok || kind != c.kind || mime != c.mime {
			t.Errorf("archiveMediaKind(%q) = %q, %q, %v; want %q, %q, %v",
				c.name, kind, mime, ok, c.kind, c.mime, c.ok)
		}
	}
}
