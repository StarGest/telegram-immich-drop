package telegram

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/exif"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

type resolvedMeta struct {
	TargetTimestamp int64
	Timezone        string
	DateSource      string
	NaiveExifLocal  *string
	Lat             *float64
	Lon             *float64
	GeoKind         string
	GeoSender       bool
	GeoDiff         int64
	GeoChain        string
	GeoRoot         string
}

type geoResult struct {
	Lat    float64
	Lon    float64
	TzName string
	Kind   string
	Sender bool
	Diff   int64
	Chain  []int64
	Root   string
	Found  bool
}

type resolveScope struct {
	uploaderID int64
	senderID   *int64
	batchID    int64
}

func forwardInfo(origin *models.MessageOrigin) (senderID *int64, senderName string, date int64) {
	if origin == nil {
		return nil, "", 0
	}

	switch origin.Type {
	case models.MessageOriginTypeUser:
		if origin.MessageOriginUser == nil {
			return nil, "", 0
		}
		u := origin.MessageOriginUser
		id := u.SenderUser.ID
		name := strings.TrimSpace(u.SenderUser.FirstName + " " + u.SenderUser.LastName)
		if name == "" {
			name = u.SenderUser.Username
		}
		return &id, name, int64(u.Date)

	case models.MessageOriginTypeHiddenUser:
		if origin.MessageOriginHiddenUser == nil {
			return nil, "", 0
		}
		h := origin.MessageOriginHiddenUser
		return nil, h.SenderUserName, int64(h.Date)
	}

	return nil, "", 0
}

func (t *Bot) resolveGeo(ctx context.Context, scope resolveScope, target int64) geoResult {
	// the closest in time wins between the tracker and the photos in immich; a conflicting
	// track drops out, a neighbour upload may carry the same spoofed point
	tr, trOK := t.trackerGeo(ctx, scope, target)
	conflict := trOK && tr.Kind == geoKindConflict
	if im, ok := t.immichGeo(ctx, scope, target); ok && (!trOK || conflict || absInt(im.Diff) < absInt(tr.Diff)) {
		return im
	}
	if trOK {
		return tr
	}

	_, wideDur := t.geoWindows(ctx, scope.uploaderID)
	wide := int64(wideDur.Seconds())
	if scope.senderID != nil && *scope.senderID != scope.uploaderID {
		if batch, ok := t.nearestGeoBatch(ctx, *scope.senderID, target, wide, scope.batchID); ok {
			return inheritedGeo(true, batch, target)
		}
	}

	if batch, ok := t.nearestGeoBatch(ctx, scope.uploaderID, target, wide, scope.batchID); ok {
		return inheritedGeo(false, batch, target)
	}

	return geoResult{}
}

// the window covers the whole chain: a re-sent copy 0 min away must not carry geo inherited from 36 h away
func (t *Bot) nearestGeoBatch(ctx context.Context, tgID, target, window, excludeID int64) (db.Batch, bool) {
	batches, err := t.db.NearestBatches(ctx, tgID, target, window, excludeID, 20)
	if err != nil {
		t.logger.Warn("nearest batches failed", "tg_id", tgID, "err", err)
		return db.Batch{}, false
	}
	for _, b := range batches {
		if chainSpan(b, target) <= window {
			return b, true
		}
	}
	return db.Batch{}, false
}

func chainSpan(b db.Batch, target int64) int64 {
	span := target - b.TargetTimestamp
	if span < 0 {
		span = -span
	}
	for _, s := range parseGeoChain(b.GeoChain) {
		span += s
	}
	return span
}

func (t *Bot) geoWindows(ctx context.Context, tgID int64) (tracker, geo time.Duration) {
	tracker, geo = t.cfg.TrackerMatchWindow, t.cfg.BatchGeoFallbackWindow
	if user, ok, err := t.db.User(ctx, tgID); err == nil && ok {
		tracker = time.Duration(t.trackerWindow(user)) * time.Minute
		geo = time.Duration(t.geoWindow(user)) * time.Hour
	}
	return tracker, geo
}

func (t *Bot) trackerGeo(ctx context.Context, scope resolveScope, target int64) (geoResult, bool) {
	trackerWindow, _ := t.geoWindows(ctx, scope.uploaderID)
	maxWindow := int64(trackerWindow.Seconds())
	if maxWindow <= 0 {
		return geoResult{}, false
	}
	ring := int64(20 * time.Minute / time.Second)
	if maxWindow > 6*ring {
		ring = maxWindow / 6
	}
	if ring > maxWindow {
		ring = maxWindow
	}

	for window := ring; ; window += ring {
		if window > maxWindow {
			window = maxWindow
		}

		if scope.senderID != nil && *scope.senderID != scope.uploaderID {
			if loc, ok := t.nearestLocation(ctx, *scope.senderID, target, window); ok {
				if t.trackConflict(ctx, *scope.senderID, target, window) {
					return conflictResult(), true
				}
				return trackerResult(loc, target, true), true
			}
		}
		if loc, ok := t.nearestLocation(ctx, scope.uploaderID, target, window); ok {
			if t.trackConflict(ctx, scope.uploaderID, target, window) {
				return conflictResult(), true
			}
			return trackerResult(loc, target, false), true
		}

		if window >= maxWindow {
			break
		}
	}
	return geoResult{}, false
}

// looks both before and after the capture time, so a spoofed first point cannot win by being first
func (t *Bot) trackConflict(ctx context.Context, tgID, target, window int64) bool {
	if t.cfg.TrackerMaxSpeed <= 0 {
		return false
	}
	locs, err := t.db.LocationsBetween(ctx, tgID, target-window, target+window, trackCheckLimit)
	if err != nil {
		t.logger.Warn("track check failed", "tg_id", tgID, "err", err)
		return false
	}
	_, n := geo.Chains(trackPoints(locs), t.cfg.TrackerMaxSpeed)
	if n > 1 {
		t.logger.Info("track conflict", "tg_id", tgID, "target", target, "points", len(locs), "chains", n)
	}
	return n > 1
}

// a few hours of a 1 s interval tracker
const trackCheckLimit = 20000

func trackPoints(locs []db.Location) []geo.Point {
	points := make([]geo.Point, len(locs))
	for i, x := range locs {
		points[i] = geo.Point{Lat: x.Lat, Lon: x.Lon, At: x.Timestamp}
		if x.Accuracy != nil {
			points[i].Accuracy = *x.Accuracy
		}
	}
	return points
}

// the track around the capture time has impossible jumps, so no geo is better than a wrong one
func conflictResult() geoResult {
	return geoResult{Kind: geoKindConflict}
}

func trackerResult(loc db.Location, target int64, fromSender bool) geoResult {
	return geoResult{
		Lat: loc.Lat, Lon: loc.Lon, TzName: loc.TzName, Found: true,
		Kind: geoKindTracker, Sender: fromSender, Diff: target - loc.Timestamp, Root: loc.Source,
	}
}

func inheritedGeo(fromSender bool, batch db.Batch, target int64) geoResult {
	diff := target - batch.TargetTimestamp
	return geoResult{
		Lat: *batch.Lat, Lon: *batch.Lon, TzName: batch.Timezone, Found: true,
		Kind: geoKindNeighbor, Sender: fromSender, Diff: diff,
		Chain: append([]int64{absInt(diff)}, parseGeoChain(batch.GeoChain)...),
		Root:  batch.GeoRoot,
	}
}

func absInt(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// diff is target minus the neighbour time: positive means the neighbour is earlier.
// chain holds unsigned steps, so only a single hop can say earlier or later
func geoChainLabel(l *i18n.Locale, fromSender bool, diff int64, chain []int64, root string) string {
	label := l.T("meta.neighbor")
	if fromSender {
		label = l.T("meta.neighbor_sender")
	}

	var total int64
	for _, s := range chain {
		total += s
	}

	switch {
	case total < 60:
		label += l.T("meta.same_time")
	case len(chain) == 1 && diff > 0:
		label += l.T("meta.time_earlier", humanSpan(l, total))
	case len(chain) == 1:
		label += l.T("meta.time_later", humanSpan(l, total))
	default:
		label += l.T("meta.time_chain", len(chain), humanSpan(l, total))
	}

	if root != "" {
		label += l.T("meta.geo_root", root)
	}
	return label
}

func parseGeoChain(s string) []int64 {
	if s == "" {
		return nil
	}
	fields := strings.Split(s, ",")
	chain := make([]int64, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64)
		if err != nil || v < 0 {
			continue
		}
		chain = append(chain, v)
	}
	return chain
}

func encodeGeoChain(chain []int64) string {
	if len(chain) == 0 {
		return ""
	}
	parts := make([]string, 0, len(chain))
	for _, s := range chain {
		parts = append(parts, strconv.FormatInt(s, 10))
	}
	return strings.Join(parts, ",")
}

const (
	geoKindExif     = "exif"
	geoKindTracker  = "tracker"
	geoKindNeighbor = "neighbor"
	geoKindConflict = "conflict"
	geoKindImmich   = "immich"
	geoKindDup      = "duplicate"
	geoKindAsImmich = "as_immich"
	geoKindManual   = "manual"
)

// root codes travel down the neighbour chain, tracker roots are db.Location.Source
const (
	rootExif           = "exif"
	rootManualLocation = "manual_location"
	rootDup            = "duplicate"
	rootManualAddress  = "manual_address:"
)

// built on every card render, so the text follows the reader's language
func geoSourceText(l *i18n.Locale, b db.Batch) string {
	switch b.GeoKind {
	case geoKindExif:
		return l.T("meta.exif_file_source")
	case geoKindTracker:
		key := "meta.tracker_source"
		if b.GeoSender {
			key = "meta.tracker_source_sender"
		}
		return l.T(key, locationLabel(l, b.GeoRoot), humanDiff(l, b.GeoDiff, 0))
	case geoKindNeighbor:
		return geoChainLabel(l, b.GeoSender, b.GeoDiff, parseGeoChain(b.GeoChain), geoRootText(l, b.GeoRoot))
	case geoKindImmich:
		return l.T("meta.immich_source", humanDiff(l, b.GeoDiff, 0))
	case geoKindAsImmich:
		return l.T("meta.as_immich_source")
	case geoKindDup:
		return l.T("meta.dup_source")
	case geoKindConflict:
		return l.T("meta.track_conflict")
	case geoKindManual:
		return geoRootText(l, b.GeoRoot)
	default:
		return ""
	}
}

func geoRootText(l *i18n.Locale, root string) string {
	if addr, ok := strings.CutPrefix(root, rootManualAddress); ok {
		return l.T("binput.manual_origin", addr)
	}
	switch root {
	case rootExif:
		return l.T("meta.exif_file_root")
	case rootImmich:
		return l.T("meta.immich_root")
	case rootDup:
		return l.T("meta.dup_root")
	case rootManualLocation:
		return l.T("handlers.geo_origin_manual_location")
	case "":
		return ""
	default:
		return locationRoot(l, root)
	}
}

func locationLabel(l *i18n.Locale, source string) string {
	switch source {
	case "traccar":
		return l.T("meta.label_traccar")
	case "owntracks":
		return l.T("meta.label_owntracks")
	case db.SourceTelegram:
		return l.T("meta.label_telegram")
	default:
		return l.T("meta.label_tracker")
	}
}

func locationRoot(l *i18n.Locale, source string) string {
	switch source {
	case "traccar":
		return l.T("meta.root_traccar")
	case "owntracks":
		return l.T("meta.root_owntracks")
	case db.SourceTelegram:
		return l.T("meta.root_telegram")
	default:
		return l.T("meta.root_tracker")
	}
}

func (t *Bot) nearestLocation(ctx context.Context, tgID int64, target, window int64) (db.Location, bool) {
	loc, ok, err := t.db.NearestLocation(ctx, tgID, target, window)
	if err != nil {
		t.logger.Warn("nearest location failed", "tg_id", tgID, "err", err)
		return db.Location{}, false
	}
	return loc, ok
}

func (t *Bot) resolveMetadata(ctx context.Context, batch db.Batch, msg *models.Message, exifMeta exif.Metadata) resolvedMeta {
	scope := resolveScope{
		uploaderID: batch.TgID,
		senderID:   batch.ForwardSenderTgID,
		batchID:    batch.BatchID,
	}

	msgUTC := int64(msg.Date)
	dateSource := "message"
	if originDate := forwardDate(msg.ForwardOrigin); originDate > 0 {
		msgUTC = originDate
		dateSource = "forward"
	}

	// look up the track at shooting time when exif pins it to an instant;
	// a naive exif time needs the geo first to learn its zone, so it starts from the message time
	geoAt := msgUTC
	switch {
	case exifMeta.DateTimeOriginal != nil:
		geoAt = exifMeta.DateTimeOriginal.Unix()
	case exifMeta.CreateDateUTC != nil:
		geoAt = exifMeta.CreateDateUTC.Unix()
	}

	geo := geoResult{}
	if exifMeta.GPS != nil {
		tzName, _ := t.tz.Resolve(exifMeta.GPS.Lat, exifMeta.GPS.Lon, time.Unix(geoAt, 0))
		geo = geoResult{
			Lat: exifMeta.GPS.Lat, Lon: exifMeta.GPS.Lon,
			TzName: tzName, Kind: geoKindExif, Root: rootExif, Found: true,
		}
	}
	if !geo.Found {
		geo = t.resolveGeo(ctx, scope, geoAt)
	}

	result := resolvedMeta{
		GeoKind:   geo.Kind,
		GeoSender: geo.Sender,
		GeoDiff:   geo.Diff,
		GeoChain:  encodeGeoChain(geo.Chain),
		GeoRoot:   geo.Root,
	}
	if geo.Found {
		lat, lon := geo.Lat, geo.Lon
		result.Lat = &lat
		result.Lon = &lon
	}

	var geoTZ string
	if geo.Found {
		geoTZ = geo.TzName
	}
	fallbackTZ := t.cfg.DefaultTimezone.String()
	if geoTZ != "" {
		fallbackTZ = geoTZ
	}

	switch {
	case exifMeta.DateTimeOriginal != nil:
		result.TargetTimestamp = exifMeta.DateTimeOriginal.Unix()
		result.DateSource = "exif"
		result.Timezone = t.zoneFor(geoTZ, exifMeta.DateTimeOriginal)

	case exifMeta.CreateDateUTC != nil:
		result.TargetTimestamp = exifMeta.CreateDateUTC.Unix()
		result.DateSource = "exif"
		result.Timezone = t.zoneFor(geoTZ, exifMeta.CreateDateUTC)

	case exifMeta.NaiveLocal != "":
		naive := exifMeta.NaiveLocal
		result.NaiveExifLocal = &naive
		result.TargetTimestamp, result.Timezone, result.DateSource =
			t.resolveNaive(ctx, scope, naive, geo)

	case fileNameDate(exifMeta, batch, msg) != "":
		naive := fileNameDate(exifMeta, batch, msg)
		result.NaiveExifLocal = &naive
		result.TargetTimestamp, result.Timezone, result.DateSource =
			t.resolveNaive(ctx, scope, naive, geo)
		result.DateSource = "filename"

	default:
		result.TargetTimestamp = msgUTC
		result.DateSource = dateSource
		result.Timezone = fallbackTZ
	}

	return result
}

// named zone from geo wins; otherwise keep the exif offset (+09:00), utc from video tags says nothing
func (t *Bot) zoneFor(geoTZ string, at *time.Time) string {
	if geoTZ != "" {
		return geoTZ
	}
	if name := at.Location().String(); name != "UTC" && loadZone(name) != nil {
		return name
	}
	return t.cfg.DefaultTimezone.String()
}

func (t *Bot) resolveNaive(ctx context.Context, scope resolveScope, naive string, geo geoResult) (ts int64, tzName, source string) {
	if geo.Found && geo.TzName != "" {
		if loc := loadZone(geo.TzName); loc != nil {
			if parsed, ok := parseNaiveIn(naive, loc); ok {
				return parsed.Unix(), geo.TzName, "exif"
			}
		}
	}

	naiveUTC, ok := parseNaiveIn(naive, time.UTC)
	if ok {
		trackerWindow, _ := t.geoWindows(ctx, scope.uploaderID)
		window := int64(trackerWindow.Seconds())
		if loc, found, err := t.db.NearestLocationByLocal(ctx, scope.uploaderID, naiveUTC.Unix(), window); err == nil && found {
			if zone := loadZone(loc.TzName); zone != nil {
				if parsed, ok := parseNaiveIn(naive, zone); ok {
					return parsed.Unix(), loc.TzName, "exif"
				}
			}
		}

		if ts, tz, ok := t.guessOffset(ctx, scope, naiveUTC); ok {
			return ts, tz, "exif"
		}
	}

	if parsed, ok := parseNaiveIn(naive, t.cfg.DefaultTimezone); ok {
		return parsed.Unix(), t.cfg.DefaultTimezone.String(), "exif"
	}
	return time.Now().Unix(), t.cfg.DefaultTimezone.String(), "exif"
}

// one tracker query per offset; the full resolveGeo here cost ~400 queries on a single sqlite conn
func (t *Bot) guessOffset(ctx context.Context, scope resolveScope, naiveUTC time.Time) (int64, string, bool) {
	trackerWindow, _ := t.geoWindows(ctx, scope.uploaderID)
	window := int64(trackerWindow.Seconds())
	if window <= 0 {
		return 0, "", false
	}

	var (
		matchedOffset int
		matches       int
	)
	for offset := -12; offset <= 14; offset++ {
		candidate := naiveUTC.Unix() - int64(offset*3600)
		if _, ok := t.nearestLocation(ctx, scope.uploaderID, candidate, window); ok {
			matchedOffset = offset
			matches++
		}
	}

	if matches != 1 {
		return 0, "", false
	}

	name := fmt.Sprintf("%+03d:00", matchedOffset)
	return naiveUTC.Add(-time.Duration(matchedOffset) * time.Hour).Unix(), name, true
}

var offsetZoneRe = regexp.MustCompile(`^(?:UTC)?([+-])(\d{2}):(\d{2})$`)

// accepts iana names and bare offsets like +09:00 kept from exif
func loadZone(name string) *time.Location {
	if name == "" {
		return nil
	}
	if m := offsetZoneRe.FindStringSubmatch(name); m != nil {
		h, _ := strconv.Atoi(m[2])
		mins, _ := strconv.Atoi(m[3])
		secs := h*3600 + mins*60
		if m[1] == "-" {
			secs = -secs
		}
		return time.FixedZone(m[1]+m[2]+":"+m[3], secs)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return loc
}

func parseNaiveIn(naive string, loc *time.Location) (time.Time, bool) {
	for _, layout := range []string{"2006:01:02 15:04:05", "2006:01:02 15:04:05.999999999"} {
		if parsed, err := time.ParseInLocation(layout, strings.TrimSpace(naive), loc); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func forwardDate(origin *models.MessageOrigin) int64 {
	_, _, date := forwardInfo(origin)
	return date
}

var fileNameDateRe = regexp.MustCompile(`((?:19|20)\d{2})(\d{2})(\d{2})[_-](\d{2})(\d{2})(\d{2})`)

func fileNameDate(_ exif.Metadata, _ db.Batch, msg *models.Message) string {
	var name string
	switch {
	case msg.Document != nil:
		name = msg.Document.FileName
	case msg.Video != nil:
		name = msg.Video.FileName
	}
	return parseFilenameDate(name)
}

func parseFilenameDate(name string) string {
	if name == "" {
		return ""
	}

	m := fileNameDateRe.FindStringSubmatch(name)
	if m == nil {
		return ""
	}

	year, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	hour, _ := strconv.Atoi(m[4])
	minute, _ := strconv.Atoi(m[5])
	second, _ := strconv.Atoi(m[6])

	parsed := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	if parsed.Year() != year || int(parsed.Month()) != month || parsed.Day() != day {
		return ""
	}
	return parsed.Format("2006:01:02 15:04:05")
}

func humanDiff(l *i18n.Locale, a, b int64) string {
	d := a - b
	if d < 0 {
		d = -d
	}
	switch {
	case d < 60:
		return l.T("meta.diff_sec", d)
	case d < 3600:
		return l.T("meta.diff_min", d/60)
	case d < 48*3600:
		return l.T("meta.diff_h", d/3600)
	default:
		return l.T("meta.diff_d", d/86400)
	}
}

func humanSpan(l *i18n.Locale, d int64) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < 60:
		return l.T("meta.diff_sec", d)
	case d < 3600:
		return l.T("meta.diff_min", d/60)
	case d < 48*3600:
		h, m := d/3600, (d%3600)/60
		if m == 0 {
			return l.T("meta.diff_h", h)
		}
		return l.T("meta.diff_h_min", h, m)
	default:
		return l.T("meta.diff_d", d/86400)
	}
}
