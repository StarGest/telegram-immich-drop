package telegram

import (
	"path/filepath"
	"strings"

	"github.com/StarGest/telegram-immich-drop/internal/db"
)

var extMIME = map[string]struct {
	kind string
	mime string
}{
	".jpg":  {db.AssetPhoto, "image/jpeg"},
	".jpeg": {db.AssetPhoto, "image/jpeg"},
	".png":  {db.AssetPhoto, "image/png"},
	".gif":  {db.AssetPhoto, "image/gif"},
	".webp": {db.AssetPhoto, "image/webp"},
	".bmp":  {db.AssetPhoto, "image/bmp"},
	".tif":  {db.AssetPhoto, "image/tiff"},
	".tiff": {db.AssetPhoto, "image/tiff"},
	".heic": {db.AssetPhoto, "image/heic"},
	".heif": {db.AssetPhoto, "image/heif"},
	".avif": {db.AssetPhoto, "image/avif"},
	".dng":  {db.AssetPhoto, "image/x-adobe-dng"},
	".cr2":  {db.AssetPhoto, "image/x-canon-cr2"},
	".cr3":  {db.AssetPhoto, "image/x-canon-cr3"},
	".crw":  {db.AssetPhoto, "image/x-canon-crw"},
	".nef":  {db.AssetPhoto, "image/x-nikon-nef"},
	".nrw":  {db.AssetPhoto, "image/x-nikon-nrw"},
	".arw":  {db.AssetPhoto, "image/x-sony-arw"},
	".sr2":  {db.AssetPhoto, "image/x-sony-sr2"},
	".srf":  {db.AssetPhoto, "image/x-sony-srf"},
	".orf":  {db.AssetPhoto, "image/x-olympus-orf"},
	".rw2":  {db.AssetPhoto, "image/x-panasonic-rw2"},
	".raf":  {db.AssetPhoto, "image/x-fuji-raf"},
	".pef":  {db.AssetPhoto, "image/x-pentax-pef"},
	".srw":  {db.AssetPhoto, "image/x-samsung-srw"},
	".raw":  {db.AssetPhoto, "image/x-raw"},
	".3fr":  {db.AssetPhoto, "image/x-hasselblad-3fr"},
	".x3f":  {db.AssetPhoto, "image/x-sigma-x3f"},
	".insp": {db.AssetPhoto, "image/jpeg"},
	".mov":  {db.AssetVideo, "video/quicktime"},
	".mp4":  {db.AssetVideo, "video/mp4"},
	".m4v":  {db.AssetVideo, "video/x-m4v"},
	".mkv":  {db.AssetVideo, "video/x-matroska"},
	".webm": {db.AssetVideo, "video/webm"},
	".3gp":  {db.AssetVideo, "video/3gpp"},
	".avi":  {db.AssetVideo, "video/x-msvideo"},
}

func documentKind(name, mime string) (kind, outMIME string, ok bool) {
	ext := strings.ToLower(filepath.Ext(name))
	if known, found := extMIME[ext]; found {
		if mime == "" || mime == "application/octet-stream" || strings.HasPrefix(mime, "application/") {
			return known.kind, known.mime, true
		}
	}

	switch {
	case strings.HasPrefix(mime, "video/"):
		return db.AssetVideo, mime, true
	case strings.HasPrefix(mime, "image/"):
		return db.AssetPhoto, mime, true
	}
	return "", "", false
}
