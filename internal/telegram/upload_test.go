package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

func TestAssetOrigins(t *testing.T) {
	cases := []struct {
		name       string
		ownGPS     bool
		ownDate    bool
		manualGeo  bool
		manualDate bool
		wantGeo    string
		wantDate   string
	}{
		{"оба из EXIF", true, true, false, false, db.OriginExif, db.OriginExif},
		{"EXIF нет", false, false, false, false, db.OriginOther, db.OriginOther},
		{"гео задано вручную", true, true, true, false, db.OriginOther, db.OriginExif},
		{"дата задана вручную", true, true, false, true, db.OriginExif, db.OriginOther},
	}

	for _, c := range cases {
		batch := db.Batch{ManualGeoOverride: c.manualGeo, ManualDateOverride: c.manualDate}
		geo, date := assetOrigins(batch, c.ownGPS, c.ownDate)
		if geo != c.wantGeo || date != c.wantDate {
			t.Errorf("%s: assetOrigins = %q, %q; want %q, %q",
				c.name, geo, date, c.wantGeo, c.wantDate)
		}
	}
}

func TestLiveBase(t *testing.T) {
	cases := map[string]string{
		"IMG_1234.HEIC": "img_1234",
		"img_1234.mov":  "img_1234",
		"IMG_1234.MOV":  "img_1234",
		"IMG_1234.JPG":  "img_1234",
		"photo.jpeg":    "photo",
		"clip.MP4":      "clip",
		"notes.txt":     "",
		"":              "",
		"README":        "",
	}

	for in, want := range cases {
		if got := liveBase(in); got != want {
			t.Errorf("liveBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadyLivePairs(t *testing.T) {
	assets := map[string]liveEntry{
		"1:img_1": {PhotoID: "photo-1", VideoID: "video-1"},
		"1:img_2": {PhotoID: "photo-2"},
		"2:img_3": {VideoID: "video-3"},
	}

	pairs := readyLivePairs(assets)
	if len(pairs) != 1 {
		t.Fatalf("pairs = %d, want 1: %+v", len(pairs), pairs)
	}
	if pairs[0].Base != "1:img_1" || pairs[0].PhotoID != "photo-1" || pairs[0].VideoID != "video-1" {
		t.Errorf("pair = %+v", pairs[0])
	}

	if got := readyLivePairs(nil); got != nil {
		t.Errorf("empty assets = %+v, want nil", got)
	}
}

func TestPurgeLiveSeen(t *testing.T) {
	seen := map[string]liveEntry{
		"1:old": {PhotoID: "p", VideoID: "v", At: time.Now().Add(-livePairTTL - time.Minute)},
		"1:new": {PhotoID: "p2", VideoID: "v2", At: time.Now()},
	}

	purgeLiveSeen(seen)
	if _, ok := seen["1:old"]; ok {
		t.Error("stale entry not removed")
	}
	if _, ok := seen["1:new"]; !ok {
		t.Error("fresh entry removed")
	}
}

func TestFileOrigins(t *testing.T) {
	cases := []struct {
		name      string
		geo       string
		date      string
		hasGeo    bool
		duplicate bool
		wantGeo   string
		wantDate  string
	}{
		{"EXIF и общий гео есть", db.OriginExif, db.OriginExif, true, false, db.OriginExif, db.OriginExif},
		{"EXIF, общего гео нет", db.OriginExif, db.OriginExif, false, false, db.OriginExif, db.OriginExif},
		{"гео от бота, общего гео нет", db.OriginOther, db.OriginOther, false, false, "", db.OriginOther},
		{"гео от бота, общего гео есть", db.OriginOther, db.OriginOther, true, false, db.OriginOther, db.OriginOther},
		{"дубликат с EXIF", db.OriginExif, db.OriginExif, true, true, db.OriginExif, db.OriginExif},
		{"дубликат без EXIF", db.OriginOther, db.OriginOther, true, true, "", ""},
	}

	for _, c := range cases {
		geo, date := fileOrigins(c.geo, c.date, c.hasGeo, c.duplicate)
		if geo != c.wantGeo || date != c.wantDate {
			t.Errorf("%s: fileOrigins = %q, %q; want %q, %q",
				c.name, geo, date, c.wantGeo, c.wantDate)
		}
	}
}

func TestCardTextMetadataStats(t *testing.T) {
	batch := db.Batch{
		BatchID:         1,
		Status:          db.BatchCompleted,
		PhotosCount:     4,
		GeoExifCount:    2,
		GeoOtherCount:   1,
		DateExifCount:   3,
		DateOtherCount:  1,
		TargetTimestamp: 1700000000,
		Timezone:        "UTC",
	}

	got := cardText(i18n.Default(), batch, "", maps.Default, "", "")
	want := "📷 <b>EXIF:</b> гео - 2 из 4, дата - 3 из 4\n↳ <i>Остальное подобрано автоматически</i>"
	if !strings.Contains(got, want) {
		t.Errorf("cardText missing %q:\n%s", want, got)
	}
	if strings.Contains(got, "Без гео") {
		t.Errorf("cardText still shows a separate no-geo line:\n%s", got)
	}

	empty := db.Batch{
		BatchID:         2,
		Status:          db.BatchCompleted,
		PhotosCount:     2,
		TargetTimestamp: 1700000000,
		Timezone:        "UTC",
	}
	if got := cardText(i18n.Default(), empty, "", maps.Default, "", ""); !strings.Contains(got, "📷 <b>EXIF:</b> своих гео и даты нет") {
		t.Errorf("stats line missing for a batch without origin data:\n%s", got)
	}
}

func TestCardTextStageIsNotDoubleEscaped(t *testing.T) {
	batch := db.Batch{
		BatchID:         1,
		Status:          db.BatchCollecting,
		PhotosCount:     1,
		TargetTimestamp: 1700000000,
		Timezone:        "UTC",
	}

	stage := "📤 Загрузка 1 из 1 · <code>a&amp;b.jpg</code>"
	got := cardText(i18n.Default(), batch, "", maps.Default, stage, "")
	if strings.Contains(got, "&amp;lt;") || strings.Contains(got, "&amp;amp;") {
		t.Fatalf("stage is escaped twice:\n%s", got)
	}
	if !strings.Contains(got, "<i>"+stage+"</i>") {
		t.Errorf("stage markup lost:\n%s", got)
	}
}

func TestMetadataStats(t *testing.T) {
	cases := []struct {
		name   string
		batch  db.Batch
		loaded int
		want   string
	}{
		{
			name:   "все файлы со своими данными",
			batch:  db.Batch{GeoExifCount: 3, DateExifCount: 3},
			loaded: 3,
			want:   "📷 <b>EXIF:</b> гео и дата есть у всех (3)",
		},
		{
			name:   "своих данных нет",
			batch:  db.Batch{GeoOtherCount: 2, DateOtherCount: 2},
			loaded: 2,
			want:   "📷 <b>EXIF:</b> своих гео и даты нет",
		},
		{
			name:   "совпадают частично",
			batch:  db.Batch{GeoExifCount: 2, DateExifCount: 2, DateOtherCount: 2},
			loaded: 4,
			want:   "📷 <b>EXIF:</b> гео - 2 из 4, дата - 2 из 4\n↳ <i>Остальное подобрано автоматически</i>",
		},
		{
			name:   "гео и дата расходятся",
			batch:  db.Batch{GeoExifCount: 1, GeoOtherCount: 2, DateExifCount: 2, DateOtherCount: 1},
			loaded: 3,
			want:   "📷 <b>EXIF:</b> гео - 1 из 3, дата - 2 из 3\n↳ <i>Остальное подобрано автоматически</i>",
		},
		{
			name:   "один файл: дата есть, гео нет",
			batch:  db.Batch{GeoOtherCount: 1, DateExifCount: 1},
			loaded: 1,
			want:   "📷 <b>EXIF:</b> дата есть, гео нет",
		},
		{
			name:   "один файл: гео и дата",
			batch:  db.Batch{GeoExifCount: 1, DateExifCount: 1},
			loaded: 1,
			want:   "📷 <b>EXIF:</b> гео и дата есть",
		},
	}

	for _, c := range cases {
		if got := metadataStats(i18n.Default(), c.batch, c.loaded); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestKeepOwnGeo(t *testing.T) {
	cases := []struct {
		name     string
		ownGPS   bool
		manual   bool
		expected bool
	}{
		{"свой EXIF-гео, ручной правки нет", true, false, true},
		{"свой EXIF-гео, гео задано вручную", true, true, false},
		{"EXIF-гео нет, ручной правки нет", false, false, false},
		{"EXIF-гео нет, гео задано вручную", false, true, false},
	}

	for _, c := range cases {
		batch := db.Batch{ManualGeoOverride: c.manual}
		if got := keepOwnGeo(c.ownGPS, batch); got != c.expected {
			t.Errorf("%s: keepOwnGeo(%v, %v) = %v, want %v",
				c.name, c.ownGPS, c.manual, got, c.expected)
		}
	}
}
