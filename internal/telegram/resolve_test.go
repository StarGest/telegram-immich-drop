package telegram

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/config"
	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/maps"
)

func newTestBot(t *testing.T) (*Bot, *db.DB) {
	t.Helper()

	database, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	return &Bot{
		db: database,
		cfg: &config.Config{
			TrackerMatchWindow:     2 * time.Hour,
			BatchGeoFallbackWindow: 48 * time.Hour,
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, database
}

func TestResolveGeoPriority(t *testing.T) {
	ctx := context.Background()
	b, database := newTestBot(t)

	const (
		uploaderID = int64(10)
		senderID   = int64(20)
		target     = int64(1_700_000_000)
	)

	insert := func(tgID, ts int64, lat, lon float64) {
		t.Helper()
		if _, err := database.InsertLocation(ctx, db.Location{
			TgID: tgID, Source: db.SourceTelegram, Timestamp: ts, LocalTimestamp: ts,
			TzName: "Europe/Moscow", Lat: lat, Lon: lon,
		}); err != nil {
			t.Fatalf("insert location: %v", err)
		}
	}

	insert(uploaderID, target-60, 55.75, 37.62)
	insert(senderID, target-120, 59.93, 30.31)

	sender := senderID
	scope := resolveScope{uploaderID: uploaderID, senderID: &sender, batchID: 1}

	got := b.resolveGeo(ctx, scope, target)
	if !got.Found || got.Lat != 59.93 {
		t.Fatalf("sender point must win: %+v", got)
	}
	if !strings.Contains(geoText(got), "отправителя") || !strings.Contains(geoText(got), "геопозиции Telegram") {
		t.Errorf("source = %q", geoText(got))
	}

	scope.senderID = nil
	got = b.resolveGeo(ctx, scope, target)
	if !got.Found || got.Lat != 55.75 {
		t.Fatalf("want the uploader point: %+v", got)
	}
	if !strings.Contains(geoText(got), "геопозиции Telegram") || strings.Contains(geoText(got), "отправителя") {
		t.Errorf("source = %q", geoText(got))
	}

	farTarget := target + 10*3600
	lat, lon := 41.31, 69.24
	group := "neighbor"
	if _, _, err := database.CreateBatchIfAbsent(ctx, db.Batch{
		TgID: uploaderID, ChatID: 1, MediaGroupID: &group, TargetTimestamp: farTarget,
		Timezone: "Asia/Tashkent", DateSource: "message", Status: db.BatchCompleted,
		Lat: &lat, Lon: &lon, LastActivityAt: farTarget,
	}); err != nil {
		t.Fatalf("create batch: %v", err)
	}

	scope.batchID = 0
	got = b.resolveGeo(ctx, scope, farTarget)
	if !got.Found || got.Lat != 41.31 {
		t.Fatalf("want the neighbour upload: %+v", got)
	}
	if !strings.Contains(geoText(got), "другой вашей загрузки") {
		t.Errorf("source = %q", geoText(got))
	}

	got = b.resolveGeo(ctx, scope, target-1000*3600)
	if got.Found {
		t.Fatalf("nothing must be found: %+v", got)
	}
}

func TestCardTextAlbumLink(t *testing.T) {
	albumID, albumName := "abc", "Trip"
	batch := db.Batch{
		BatchID: 1, Status: db.BatchCompleted, Timezone: "UTC",
		TargetTimestamp: 1_700_000_000, PhotosCount: 1,
		AlbumID: &albumID, AlbumName: &albumName,
	}

	withLink := cardText(i18n.Default(), batch, "https://immich.example.com/", maps.Default, "", "")
	if !strings.Contains(withLink, "https://immich.example.com/albums/abc") {
		t.Errorf("no album link: %q", withLink)
	}
	if !strings.Contains(withLink, ">Открыть альбом в Immich</a>") {
		t.Errorf("album link without readable text: %q", withLink)
	}

	without := cardText(i18n.Default(), batch, "", maps.Default, "", "")
	if strings.Contains(without, "/albums/") {
		t.Errorf("no link expected: %q", without)
	}
}

func TestCardTextMapLink(t *testing.T) {
	lat, lon := 55.75, 37.62
	batch := db.Batch{
		BatchID: 1, Status: db.BatchCompleted, Timezone: "UTC",
		TargetTimestamp: 1_700_000_000, PhotosCount: 1, Lat: &lat, Lon: &lon,
	}

	got := cardText(i18n.Default(), batch, "", maps.OSM, "", "")
	if !strings.Contains(got, `href="https://www.openstreetmap.org/?mlat=55.75000&amp;mlon=37.62000`) {
		t.Errorf("no map link: %q", got)
	}
	if !strings.Contains(got, ">Открыть на OpenStreetMap</a>") {
		t.Errorf("link without readable text: %q", got)
	}

	yandex := cardText(i18n.Default(), batch, "", maps.Yandex, "", "")
	if !strings.Contains(yandex, "yandex.ru/maps/?pt=37.62000,55.75000") {
		t.Errorf("no yandex link: %q", yandex)
	}
	if !strings.Contains(yandex, ">Открыть на Яндекс.Картах</a>") {
		t.Errorf("yandex link without text: %q", yandex)
	}

	batch.Lat, batch.Lon = nil, nil
	if strings.Contains(cardText(i18n.Default(), batch, "", maps.OSM, "", ""), "openstreetmap") {
		t.Error("no geo, no map link")
	}
}

func TestCardKeyboardDescriptionActions(t *testing.T) {
	desc := "hello"
	batch := db.Batch{BatchID: 7, Status: db.BatchCompleted, AppliedDescription: &desc}

	hasButton := func(b db.Batch, data string) bool {
		for _, row := range cardKeyboard(i18n.Default(), b, db.User{}, b.FailedCount, time.Now()).InlineKeyboard {
			for _, btn := range row {
				if btn.CallbackData == data {
					return true
				}
			}
		}
		return false
	}

	if !hasButton(batch, "b:7:desc") {
		t.Error("no button to the description page")
	}
	if hasButton(batch, "b:7:descclear") {
		t.Error("clear description belongs to the description page, not the card")
	}
	if hasButton(batch, "b:7:desclast") {
		t.Error("apply description belongs to the description page")
	}
}

func TestCardTextBatchLabel(t *testing.T) {
	group := "g1"
	batch := db.Batch{
		BatchID: 1, Status: db.BatchCollecting, Timezone: "UTC",
		TargetTimestamp: 1_700_000_000, SourceSentAt: 1_700_000_000,
		PhotosCount: 2, MediaGroupID: &group,
	}

	got := cardText(i18n.Default(), batch, "", maps.Default, "", "")
	if !strings.Contains(got, "🧩 Пачка от 14.11, 22:13") {
		t.Errorf("no batch label: %q", got)
	}

	batch.MediaGroupID = nil
	if strings.Contains(cardText(i18n.Default(), batch, "", maps.Default, "", ""), "🧩") {
		t.Error("a single photo has no batch label")
	}

	batch.MediaGroupID = &group
	batch.SourceSentAt = 0
	if strings.Contains(cardText(i18n.Default(), batch, "", maps.Default, "", ""), "🧩") {
		t.Error("no send time, no label")
	}
}

func TestCardTextCollectingHeader(t *testing.T) {
	group := "g1"
	batch := db.Batch{
		BatchID: 1, Status: db.BatchCollecting, Timezone: "UTC",
		TargetTimestamp: 1_700_000_000, PhotosCount: 3, MediaGroupID: &group,
	}
	l := i18n.Get("en")

	if got := cardText(l, batch, "", maps.Default, "uploading", ""); !strings.Contains(got, "Uploading") {
		t.Errorf("a file in flight must say uploading: %q", got)
	}
	got := cardText(l, batch, "", maps.Default, "", "")
	if strings.Contains(got, "Uploading") || !strings.Contains(got, "Uploaded: 3") {
		t.Errorf("an idle open batch is uploaded: %q", got)
	}
}

func TestDocumentKind(t *testing.T) {
	cases := []struct {
		name, mime, kind, outMIME string
		ok                        bool
	}{
		{"IMG_1.CR2", "application/octet-stream", db.AssetPhoto, "image/x-canon-cr2", true},
		{"a.heic", "", db.AssetPhoto, "image/heic", true},
		{"clip.mov", "application/octet-stream", db.AssetVideo, "video/quicktime", true},
		{"p.jpg", "image/jpeg", db.AssetPhoto, "image/jpeg", true},
		{"v.mp4", "video/mp4", db.AssetVideo, "video/mp4", true},
		{"doc.pdf", "application/pdf", "", "", false},
		{"archive.zip", "application/zip", "", "", false},
	}
	for _, c := range cases {
		kind, mime, ok := documentKind(c.name, c.mime)
		if ok != c.ok || kind != c.kind || mime != c.outMIME {
			t.Errorf("%s: got (%q,%q,%v)", c.name, kind, mime, ok)
		}
	}
}

func TestPeriodAlbumActive(t *testing.T) {
	now := time.Now()
	u := db.User{PeriodAlbumID: "x", PeriodAlbumUntil: now.Add(time.Hour).Unix()}
	if !periodAlbumActive(u, now) {
		t.Error("must be active")
	}
	u.PeriodAlbumUntil = now.Add(-time.Minute).Unix()
	if periodAlbumActive(u, now) {
		t.Error("expired")
	}
	if periodAlbumActive(db.User{PeriodAlbumUntil: now.Add(time.Hour).Unix()}, now) {
		t.Error("no album, not active")
	}
}

func TestParseDuration(t *testing.T) {
	ok := map[string]time.Duration{
		"12ч": 12 * time.Hour, "36 часов": 36 * time.Hour, "5д": 120 * time.Hour,
		"2 нед": 14 * 24 * time.Hour, "1 мес": 30 * 24 * time.Hour,
		"2д 12ч": 60 * time.Hour, "90 мин": 90 * time.Minute, "3d": 72 * time.Hour,
	}
	for in, want := range ok {
		if got, valid := parseDuration(in); !valid || got != want {
			t.Errorf("%q: got %v %v, want %v", in, got, valid, want)
		}
	}
	for _, in := range []string{"", "abc", "5", "1мин", "400д"} {
		if _, valid := parseDuration(in); valid {
			t.Errorf("%q must not parse", in)
		}
	}
}

func TestPeriodByCode(t *testing.T) {
	cases := map[string]time.Duration{
		"1h": time.Hour, "10h": 10 * time.Hour, "1d": 24 * time.Hour,
		"14d": 14 * 24 * time.Hour, "1mo": 30 * 24 * time.Hour,
	}
	for code, want := range cases {
		opt, ok := periodByCode(i18n.Default(), code)
		if !ok || opt.Dur != want {
			t.Errorf("%q: got %v %v, want %v", code, opt.Dur, ok, want)
		}
	}
	for _, code := range []string{"0h", "11h", "15d", "2w", "h"} {
		if _, ok := periodByCode(i18n.Default(), code); ok {
			t.Errorf("%q must not parse", code)
		}
	}
}

func TestGeoChainLabel(t *testing.T) {
	cases := []struct {
		name       string
		fromSender bool
		diff       int64
		chain      []int64
		root       string
		want       string
	}{
		{
			name:  "neighbour is later",
			diff:  -130140,
			chain: []int64{130140},
			root:  "трекер Traccar",
			want:  "взято из другой вашей загрузки, её время на 36 ч 9 мин позже; там гео из: трекер Traccar",
		},
		{
			name:  "neighbour is earlier",
			diff:  1200,
			chain: []int64{1200},
			root:  "трекер Traccar",
			want:  "взято из другой вашей загрузки, её время на 20 мин раньше; там гео из: трекер Traccar",
		},
		{
			name:  "chain sums the steps",
			diff:  -1200,
			chain: []int64{1200, 1260, 3600},
			root:  "трекер Traccar",
			want:  "взято из другой вашей загрузки через цепочку из 3 загрузок, разница во времени в сумме 1 ч 41 мин; там гео из: трекер Traccar",
		},
		{
			name:  "same time",
			diff:  30,
			chain: []int64{30},
			root:  "трекер Traccar",
			want:  "взято из другой вашей загрузки с тем же временем; там гео из: трекер Traccar",
		},
		{
			name:       "sender, no root",
			fromSender: true,
			diff:       1200,
			chain:      []int64{1200},
			want:       "взято из другой загрузки отправителя, её время на 20 мин раньше",
		},
	}

	for _, c := range cases {
		if got := geoChainLabel(i18n.Default(), c.fromSender, c.diff, c.chain, c.root); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestChainSpan(t *testing.T) {
	// the re-sent copy sits 0 s away but carries a 36 h hop, so a 12 h window must reject it
	copyOf := db.Batch{TargetTimestamp: 1000, GeoChain: "130140"}
	if got := chainSpan(copyOf, 1000); got != 130140 {
		t.Errorf("span = %d, want 130140", got)
	}
	if got := chainSpan(db.Batch{TargetTimestamp: 1000}, 400); got != 600 {
		t.Errorf("span without chain = %d, want 600", got)
	}
}

func TestGeoChainRoundTrip(t *testing.T) {
	cases := [][]int64{nil, {0}, {1200}, {1200, 1260, 3600}}
	for _, c := range cases {
		got := parseGeoChain(encodeGeoChain(c))
		if len(got) != len(c) {
			t.Fatalf("%v: got %v", c, got)
		}
		for i := range c {
			if got[i] != c[i] {
				t.Errorf("%v: got %v", c, got)
			}
		}
	}
}

func TestResolveGeoRings(t *testing.T) {
	ctx := context.Background()
	b, database := newTestBot(t)

	const (
		uploaderID = int64(10)
		senderID   = int64(20)
		target     = int64(1_700_000_000)
	)

	insert := func(tgID, ts int64, lat, lon float64) {
		t.Helper()
		if _, err := database.InsertLocation(ctx, db.Location{
			TgID: tgID, Source: db.SourceTelegram, Timestamp: ts, LocalTimestamp: ts,
			TzName: "Europe/Moscow", Lat: lat, Lon: lon,
		}); err != nil {
			t.Fatalf("insert location: %v", err)
		}
	}

	insert(uploaderID, target-600, 55.75, 37.62)
	insert(senderID, target-6000, 59.93, 30.31)

	sender := senderID
	got := b.resolveGeo(ctx, resolveScope{uploaderID: uploaderID, senderID: &sender, batchID: 1}, target)
	if !got.Found || got.Lat != 55.75 {
		t.Fatalf("the closer uploader point must win: %+v", got)
	}
	if strings.Contains(geoText(got), "отправителя") {
		t.Errorf("source = %q", geoText(got))
	}

	insert(senderID, target-300, 59.93, 30.31)
	got = b.resolveGeo(ctx, resolveScope{uploaderID: uploaderID, senderID: &sender, batchID: 1}, target)
	if !got.Found || got.Lat != 59.93 {
		t.Fatalf("sender wins within one ring: %+v", got)
	}
}

func TestResolveGeoConflict(t *testing.T) {
	ctx := context.Background()
	b, database := newTestBot(t)
	b.cfg.TrackerMaxSpeed = 250

	const (
		uploaderID = int64(10)
		target     = int64(1_700_000_000)
	)
	insert := func(ts int64, lat, lon float64) {
		t.Helper()
		if _, err := database.InsertLocation(ctx, db.Location{
			TgID: uploaderID, Source: "traccar", Timestamp: ts, LocalTimestamp: ts,
			TzName: "Europe/Moscow", Lat: lat, Lon: lon,
		}); err != nil {
			t.Fatalf("insert location: %v", err)
		}
	}

	lat, lon := 55.60, 37.70
	if _, _, err := database.CreateBatchIfAbsent(ctx, db.Batch{
		TgID: uploaderID, ChatID: 1, TargetTimestamp: target - 600, Timezone: "Europe/Moscow",
		DateSource: "exif", Status: db.BatchCompleted, Lat: &lat, Lon: &lon, LastActivityAt: target,
	}); err != nil {
		t.Fatalf("create batch: %v", err)
	}

	scope := resolveScope{uploaderID: uploaderID}
	insert(target-120, 55.600, 37.70)
	insert(target+120, 55.601, 37.70)
	if got := b.resolveGeo(ctx, scope, target); !got.Found || (got.Kind == geoKindConflict) {
		t.Fatalf("a clean track must give geo: %+v", got)
	}

	// spoofed point 25 km away, closest to the capture time
	insert(target-10, 55.80, 37.40)
	got := b.resolveGeo(ctx, scope, target)
	if got.Found || !(got.Kind == geoKindConflict) {
		t.Fatalf("a jumping track must give no geo: %+v", got)
	}
	if !strings.Contains(geoText(got), "противоречивый") {
		t.Errorf("source = %q", geoText(got))
	}

	b.cfg.TrackerMaxSpeed = 0
	if got := b.resolveGeo(ctx, scope, target); !got.Found || got.Lat != 55.80 {
		t.Fatalf("zero speed turns the check off: %+v", got)
	}
}

func TestApproxGeo(t *testing.T) {
	lat, lon := 55.75, 37.61
	base := db.Batch{Lat: &lat, Lon: &lon, DateSource: "forward", GeoOtherCount: 2}

	cases := []struct {
		name string
		edit func(b *db.Batch)
		want bool
	}{
		{"forward date, tracker geo", func(*db.Batch) {}, true},
		{"message date", func(b *db.Batch) { b.DateSource = "message" }, true},
		{"exif date", func(b *db.Batch) { b.DateSource = "exif" }, false},
		{"manual geo", func(b *db.Batch) { b.ManualGeoOverride = true }, false},
		{"all files have gps", func(b *db.Batch) { b.GeoExifCount, b.GeoOtherCount = 2, 0 }, false},
		{"no geo", func(b *db.Batch) { b.Lat = nil }, false},
	}
	for _, c := range cases {
		b := base
		c.edit(&b)
		if got := approxGeo(b); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func geoText(g geoResult) string {
	return geoSourceText(i18n.Default(), db.Batch{
		GeoKind: g.Kind, GeoSender: g.Sender, GeoDiff: g.Diff,
		GeoChain: encodeGeoChain(g.Chain), GeoRoot: g.Root,
	})
}

func TestGeoSourceText(t *testing.T) {
	en, ru := i18n.Get("en"), i18n.Get("ru")
	cases := []struct {
		name string
		b    db.Batch
		l    *i18n.Locale
		want string
	}{
		{"exif en", db.Batch{GeoKind: geoKindExif, GeoRoot: rootExif}, en, en.T("meta.exif_file_source")},
		{"manual location en", db.Batch{GeoKind: geoKindManual, GeoRoot: rootManualLocation}, en, en.T("handlers.geo_origin_manual_location")},
		{"manual address ru", db.Batch{GeoKind: geoKindManual, GeoRoot: rootManualAddress + "Москва"}, ru, "задано вручную: Москва"},
		{"neighbour of manual en", db.Batch{GeoKind: geoKindNeighbor, GeoDiff: 0, GeoChain: "0", GeoRoot: rootManualLocation}, en,
			en.T("meta.neighbor") + en.T("meta.same_time") + en.T("meta.geo_root", en.T("handlers.geo_origin_manual_location"))},
		{"tracker en", db.Batch{GeoKind: geoKindTracker, GeoRoot: "traccar", GeoDiff: -600}, en,
			en.T("meta.tracker_source", en.T("meta.label_traccar"), en.T("meta.diff_min", 10))},
	}
	for _, c := range cases {
		if got := geoSourceText(c.l, c.b); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
