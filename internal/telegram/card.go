package telegram

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

func cardText(l *i18n.Locale, b db.Batch, publicURL, mapProvider, stage, place string) string {
	var out strings.Builder

	total := b.PhotosCount + b.VideosCount
	kinds := cardKinds(l, b.PhotosCount, b.VideosCount)

	// a batch stays open for BATCH_WINDOW after the last file, idle means the files are already in immich
	switch {
	case b.Status == db.BatchCollecting && (stage != "" || total == 0):
		out.WriteString(l.T("card.collecting", total, l.Plural("card.file_plural", total)))
	case b.Status == db.BatchFailed:
		out.WriteString(l.T("card.failed"))
	default:
		out.WriteString(l.T("card.uploaded", total, l.Plural("card.file_plural", total)))
	}
	if kinds != "" {
		out.WriteString(" (" + kinds + ")")
	}
	out.WriteString("\n")

	if b.MediaGroupID != nil && b.SourceSentAt > 0 {
		out.WriteString(l.T("card.batch_sent", batchSentAt(b)))
	}

	// stage is built from locale strings plus already escaped file names
	if stage != "" && b.Status != db.BatchDeleted {
		out.WriteString("🔄 <i>" + stage + "</i>\n")
	}

	if b.DuplicatesCount > 0 {
		if b.DuplicatesCount >= total-b.FailedCount {
			out.WriteString(l.T("card.duplicates_all"))
		} else {
			out.WriteString(l.T("card.duplicates", b.DuplicatesCount, l.Plural("card.file_plural", b.DuplicatesCount)))
		}
	}
	if b.FailedCount > 0 {
		out.WriteString(l.T("card.failed_count", b.FailedCount))
	}

	var details strings.Builder
	if loaded := total - b.FailedCount; loaded > 0 {
		if stats := metadataStats(l, b, loaded); stats != "" {
			details.WriteString(stats + "\n")
		}
	}

	if b.ForwardSenderName != nil && *b.ForwardSenderName != "" {
		details.WriteString(l.T("card.from", esc(*b.ForwardSenderName)))
	}

	details.WriteString(l.T("card.date_line", cardDate(b), dateSourceLabel(l, b.DateSource)))
	geoLine := "card.geo_line"
	if approxGeo(b) {
		geoLine = "card.geo_line_approx"
	}
	details.WriteString(l.T(geoLine, cardGeo(l, b, place)))
	if b.Lat != nil && b.Lon != nil {
		details.WriteString(fmt.Sprintf("🗺 <a href=\"%s\">%s</a>\n",
			esc(maps.URL(mapProvider, *b.Lat, *b.Lon)), esc(maps.OpenLabel(l, mapProvider))))
	}

	if b.AlbumName != nil && *b.AlbumName != "" {
		details.WriteString(l.T("card.album_line", esc(*b.AlbumName)))
		if b.AlbumID != nil {
			if link := immich.AlbumLink(publicURL, *b.AlbumID); link != "" {
				details.WriteString(l.T("card.album_link", esc(link)))
			}
		}
	}
	if b.AppliedDescription != nil && *b.AppliedDescription != "" {
		desc := truncateRunes(*b.AppliedDescription, 200)
		details.WriteString(l.T("card.desc", esc(desc)))
	}

	out.WriteString("\n<blockquote>")
	out.WriteString(strings.Trim(details.String(), "\n"))
	out.WriteString("</blockquote>")
	return out.String()
}

func metadataStats(l *i18n.Locale, b db.Batch, loaded int) string {
	ownGeo, ownDate := b.GeoExifCount, b.DateExifCount
	if ownGeo == 0 && ownDate == 0 {
		return l.T("card.exif_none")
	}

	if loaded == 1 {
		switch {
		case ownGeo > 0 && ownDate > 0:
			return l.T("card.exif_both")
		case ownDate > 0:
			return l.T("card.exif_date_only")
		default:
			return l.T("card.exif_geo_only")
		}
	}

	if ownGeo >= loaded && ownDate >= loaded {
		return l.T("card.exif_all", loaded)
	}

	line := l.T("card.exif_counts", ownGeo, loaded, ownDate, loaded)
	if ownGeo < loaded || ownDate < loaded {
		line += l.T("card.exif_rest_auto")
	}
	return line
}

func cardKinds(l *i18n.Locale, photos, videos int) string {
	var parts []string
	if photos > 0 {
		parts = append(parts, l.T("card.kind_photos", photos))
	}
	if videos > 0 {
		parts = append(parts, l.T("card.kind_videos", videos))
	}
	return strings.Join(parts, ", ")
}

func batchLoc(b db.Batch) *time.Location {
	if loc := loadZone(b.Timezone); loc != nil {
		return loc
	}
	return time.UTC
}

func batchSentAt(b db.Batch) string {
	return time.Unix(b.SourceSentAt, 0).In(batchLoc(b)).Format("02.01, 15:04")
}

func cardDate(b db.Batch) string {
	loc := batchLoc(b)
	when := time.Unix(b.TargetTimestamp, 0).In(loc)
	name := b.Timezone
	if name == "" {
		name = "UTC"
	}
	return fmt.Sprintf("%s (%s) - ", when.Format("02.01.2006 15:04"), esc(name))
}

// without a capture time the track is searched at the message time, so the place may be off
func approxGeo(b db.Batch) bool {
	if b.Lat == nil || b.ManualGeoOverride {
		return false
	}
	if b.DateSource != "message" && b.DateSource != "forward" {
		return false
	}
	allOwnGPS := b.GeoExifCount > 0 && b.GeoOtherCount == 0
	return !allOwnGPS
}

func cardGeo(l *i18n.Locale, b db.Batch, place string) string {
	source := geoSourceText(l, b)
	if b.Lat == nil || b.Lon == nil {
		// tells why the tracker point was refused
		if source != "" {
			return l.T("card.geo_unknown") + " - " + esc(source)
		}
		return l.T("card.geo_unknown")
	}
	coords := fmt.Sprintf("%.5f, %.5f", *b.Lat, *b.Lon)
	if place != "" {
		coords = esc(place)
	}
	if source == "" {
		return coords
	}
	return coords + " - " + esc(source)
}

func dateSourceLabel(l *i18n.Locale, source string) string {
	switch source {
	case "exif":
		return l.T("card.date_src_exif")
	case "filename":
		return l.T("card.date_src_filename")
	case "forward":
		return l.T("card.date_src_forward")
	case "message":
		return l.T("card.date_src_message")
	case "manual":
		return l.T("card.date_src_manual")
	case dateDup, dateAsImmich:
		return l.T("card.date_src_immich")
	default:
		return l.T("card.date_src_unknown")
	}
}

const lastAlbumTTL = 24 * time.Hour

const lastCaptionTTL = 24 * time.Hour

func cardKeyboard(l *i18n.Locale, b db.Batch, user db.User, retryable int, now time.Time) *models.InlineKeyboardMarkup {
	prefix := fmt.Sprintf("b:%d:", b.BatchID)

	geoButton := l.T("card.btn_geo_add")
	if b.Lat != nil {
		geoButton = l.T("card.btn_geo_change")
	}

	rows := [][]models.InlineKeyboardButton{
		{
			{Text: l.T("card.btn_date"), CallbackData: prefix + "date"},
			{Text: geoButton, CallbackData: prefix + "geo"},
		},
	}

	if loaded := b.PhotosCount + b.VideosCount - b.FailedCount; loaded > 0 && b.GeoExifCount < loaded && b.Status != db.BatchDeleted {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("card.btn_regeo"), CallbackData: prefix + "regeo"},
		})
	}

	rows = append(rows, []models.InlineKeyboardButton{
		{Text: l.T("card.btn_desc"), CallbackData: prefix + "desc"},
		{Text: l.T("card.btn_album"), CallbackData: prefix + "album"},
	})
	if b.AlbumID != nil && *b.AlbumID != "" && b.Status != db.BatchDeleted {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("card.btn_album_manage"), CallbackData: "am:n:" + *b.AlbumID},
		})
	}

	if retryable > 0 && b.Status != db.BatchDeleted {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("card.btn_retry", retryable), CallbackData: prefix + "retry"},
		})
	}

	if b.Status == db.BatchDeleted {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("card.btn_restore"), CallbackData: prefix + "restore"},
		})
	} else {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: l.T("card.btn_delete"), CallbackData: prefix + "delete"},
		})
	}

	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func lastAlbumActive(user db.User, b db.Batch, now time.Time) bool {
	if user.LastAlbumID == "" || user.LastAlbumAt == 0 || strings.TrimSpace(user.LastAlbumName) == "" {
		return false
	}
	if now.Sub(time.Unix(user.LastAlbumAt, 0)) > lastAlbumTTL {
		return false
	}
	if b.AlbumID != nil && *b.AlbumID == user.LastAlbumID {
		return false
	}
	return b.Status != db.BatchDeleted
}

func lastAlbumButton(l *i18n.Locale, user db.User) string {
	name := strings.TrimSpace(user.LastAlbumName)
	if name == "" {
		return l.T("card.btn_recent_album")
	}
	return l.T("card.btn_to_album", truncateRunes(name, 14))
}

func lastCaptionActive(user db.User, b db.Batch, now time.Time) bool {
	if strings.TrimSpace(user.LastCaption) == "" || user.LastCaptionAt == 0 {
		return false
	}
	if now.Sub(time.Unix(user.LastCaptionAt, 0)) > lastCaptionTTL {
		return false
	}
	if b.AppliedDescription != nil && *b.AppliedDescription == user.LastCaption {
		return false
	}
	return b.Status != db.BatchDeleted
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}
