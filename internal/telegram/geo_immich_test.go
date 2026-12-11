package telegram

import (
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func pp(id string, lat, lon float64, at int64) photoPoint {
	return photoPoint{ID: id, Lat: lat, Lon: lon, At: at}
}

func TestPickPhotoGeoGroup(t *testing.T) {
	const target = 100000
	ring, max := photoRing, int64(2*3600)

	// five shots within a km, two far away but closer in time: the group wins
	points := []photoPoint{
		pp("far1", 56.0, 38.0, target+60),
		pp("far2", 56.0, 38.0001, target+90),
		pp("a", 55.0, 37.0, target+600),
		pp("b", 55.001, 37.0, target+700),
		pp("c", 55.0, 37.001, target+800),
	}
	got, ok := pickPhotoGeo(points, target, max, ring, 2000)
	if !ok || got.ID != "a" {
		t.Fatalf("got %+v ok=%v, want a", got, ok)
	}
}

func TestPickPhotoGeoSingleWaitsForCompany(t *testing.T) {
	const target = 100000
	ring, max := photoRing, int64(2*3600)

	// single hit at 10 min, a pair shows up within 2 more rings: the pair wins
	points := []photoPoint{
		pp("lone", 10.0, 10.0, target-600),
		pp("p1", 20.0, 20.0, target+1500),
		pp("p2", 20.0, 20.0005, target+1600),
	}
	got, ok := pickPhotoGeo(points, target, max, ring, 2000)
	if !ok || got.ID != "p1" {
		t.Fatalf("got %+v ok=%v, want p1", got, ok)
	}

	// company appears too late, the lone photo stays
	points[1].At, points[2].At = target+3*3600/2, target+3*3600/2+10
	got, ok = pickPhotoGeo(points, target, max, ring, 2000)
	if !ok || got.ID != "lone" {
		t.Fatalf("got %+v ok=%v, want lone", got, ok)
	}
}

func TestPickPhotoGeoEmpty(t *testing.T) {
	if _, ok := pickPhotoGeo([]photoPoint{pp("x", 1, 1, 50000)}, 100000, 7200, photoRing, 2000); ok {
		t.Fatal("found a photo outside of the window")
	}
}

func TestGeoTrusted(t *testing.T) {
	lat, lon := 55.0, 37.0
	other := 56.0
	a := immich.AssetExif{Lat: &lat, Lon: &lon, TakenAt: time.Unix(1000, 0)}

	if !geoTrusted(a, db.BotAsset{}, false) {
		t.Fatal("asset the bot never saw must be trusted")
	}
	guess := db.BotAsset{GeoOrigin: db.OriginOther, Lat: &lat, Lon: &lon}
	if geoTrusted(a, guess, true) {
		t.Fatal("what the bot applied itself must not be trusted")
	}
	edited := db.BotAsset{GeoOrigin: db.OriginOther, Lat: &other, Lon: &lon}
	if !geoTrusted(a, edited, true) {
		t.Fatal("a value that differs from the bot one is a human edit")
	}
	own := db.BotAsset{GeoOrigin: db.OriginExif, Lat: &lat, Lon: &lon}
	if !geoTrusted(a, own, true) {
		t.Fatal("own exif must be trusted")
	}
}

func TestDateEdited(t *testing.T) {
	a := immich.AssetExif{TakenAt: time.Unix(5000, 0)}
	file := int64(5000)
	if dateEdited(a, db.BotAsset{}, false, &file) {
		t.Fatal("same as the file exif is not an edit")
	}
	file = 4000
	if !dateEdited(a, db.BotAsset{}, false, &file) {
		t.Fatal("differs from the file exif")
	}
	if dateEdited(a, db.BotAsset{}, false, nil) {
		t.Fatal("without own date nothing proves an edit")
	}
	if dateEdited(a, db.BotAsset{DateOrigin: db.OriginOther, TargetTS: 5000}, true, nil) {
		t.Fatal("bot guess must not count")
	}
	if !dateEdited(a, db.BotAsset{DateOrigin: db.OriginOther, TargetTS: 4000}, true, nil) {
		t.Fatal("differs from what the bot applied")
	}
	file = 5000
	if dateEdited(a, db.BotAsset{DateOrigin: db.OriginExif}, true, &file) {
		t.Fatal("bot kept the own exif date and immich still has it")
	}
	file = 4000
	if !dateEdited(a, db.BotAsset{DateOrigin: db.OriginExif}, true, &file) {
		t.Fatal("own exif date was changed in immich after the upload")
	}
}
