package telegram

import (
	"math"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

// immich keeps only the current value, so a human edit is whatever differs from
// what the file or the bot put there

func sameCoords(a immich.AssetExif, lat, lon *float64) bool {
	if lat == nil || lon == nil || a.Lat == nil || a.Lon == nil {
		return false
	}
	return math.Abs(*a.Lat-*lat) < 1e-5 && math.Abs(*a.Lon-*lon) < 1e-5
}

// an asset geo is worth trusting unless the bot guessed it itself
func geoTrusted(a immich.AssetExif, r db.BotAsset, byBot bool) bool {
	if !a.HasGeo() {
		return false
	}
	if !byBot || r.GeoOrigin != db.OriginOther || r.ManualGeo || r.GeoConfirmed {
		return true
	}
	return !sameCoords(a, r.Lat, r.Lon)
}

// true when the date in immich was set by a person; fileDate is the own exif time of the uploaded file
func dateEdited(a immich.AssetExif, r db.BotAsset, byBot bool, fileDate *int64) bool {
	if a.TakenAt.IsZero() {
		return false
	}
	at := a.TakenAt.Unix()
	if byBot {
		if r.DateOrigin == db.OriginExif {
			return fileDate != nil && absInt(at-*fileDate) > 1
		}
		return r.ManualDate || absInt(at-r.TargetTS) > 1
	}
	return fileDate != nil && absInt(at-*fileDate) > 1
}

// the target timestamp is a unix instant, so the time zone does not matter here
func takenAt(a immich.AssetExif) int64 {
	return a.TakenAt.Unix()
}
