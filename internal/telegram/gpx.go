package telegram

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/geo"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

const (
	// keeps the file around a few MB and the query short on the single sqlite conn
	gpxMaxPoints = 20000
	gpxMaxDays   = 31
	gpxViewerURL = "https://nakarte.me"
)

var (
	errGPXFormat  = errors.New("gpx: bad range format")
	errGPXOrder   = errors.New("gpx: end before start")
	errGPXTooLong = errors.New("gpx: range too long")
)

func gpxMenuKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("gpx.btn_hour"), CallbackData: "gpx:hour"}},
		{
			{Text: l.T("gpx.btn_today"), CallbackData: "gpx:today"},
			{Text: l.T("gpx.btn_yesterday"), CallbackData: "gpx:yesterday"},
		},
		{{Text: l.T("gpx.btn_manual"), CallbackData: "gpx:manual"}},
		{{Text: l.T("gpx.btn_cancel"), CallbackData: "gpx:cancel"}},
		closeRow(l),
	}}
}

func gpxNewKeyboard(l *i18n.Locale) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: l.T("gpx.btn_new"), CallbackData: "gpx:new"}},
	}}
}

func (t *Bot) handleGPXCommand(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	t.clearPending(ctx, user.TgID)
	t.sendGPXMenu(ctx, l, msg.Chat.ID)
}

func (t *Bot) sendGPXMenu(ctx context.Context, l *i18n.Locale, chatID any) {
	t.sendMarkup(ctx, chatID, l.T("gpx.menu", esc(t.cfg.DefaultTimezone.String())), gpxMenuKeyboard(l))
}

func (t *Bot) handleGPXCallback(ctx context.Context, cq *models.CallbackQuery, user db.User, action string) {
	l := t.loc(user)
	loc := t.cfg.DefaultTimezone
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	switch action {
	case "hour":
		t.exportFromMenu(ctx, cq, user, now.Add(-time.Hour), now)
	case "today":
		t.exportFromMenu(ctx, cq, user, today, now)
	case "yesterday":
		t.exportFromMenu(ctx, cq, user, today.AddDate(0, 0, -1), today.Add(-time.Second))
	case "manual":
		t.editMessage(ctx, cq, l.T("gpx.ask_range", esc(loc.String())), cancelKeyboard(l, "gpx:cancel"))
		pending := db.PendingInput{
			TgID:      user.TgID,
			Kind:      db.PendingGPXRange,
			ExpiresAt: time.Now().Add(db.PendingInputTTL).Unix(),
		}
		if m := cq.Message.Message; m != nil {
			id := int64(m.ID)
			pending.PromptMessageID = &id
		}
		if err := t.db.SetPendingInput(ctx, pending); err != nil {
			t.logger.Error("set pending input failed", "tg_id", user.TgID, "err", err)
		}
	case "cancel":
		t.clearPending(ctx, user.TgID)
		t.editMessage(ctx, cq, l.T("gpx.cancelled"), nil)
	case "new":
		// the button sits under a document, its caption cannot become a menu
		t.clearPending(ctx, user.TgID)
		t.sendGPXMenu(ctx, l, t.chatIDOf(cq))
	}
}

func (t *Bot) exportFromMenu(ctx context.Context, cq *models.CallbackQuery, user db.User, from, to time.Time) {
	l := t.loc(user)
	t.clearPending(ctx, user.TgID)
	t.editMessage(ctx, cq, l.T("gpx.collecting", gpxLocal(from), gpxLocal(to)), nil)
	t.sendGPX(ctx, t.chatIDOf(cq), user, from, to)
}

func (t *Bot) applyGPXRangeInput(ctx context.Context, msg *models.Message, user db.User) {
	l := t.loc(user)
	if !t.cfg.Debug {
		t.clearPending(ctx, user.TgID)
		t.sendText(ctx, msg.Chat.ID, l.T("handlers.input_cancelled"))
		return
	}

	from, to, err := parseGPXRange(msg.Text, t.cfg.DefaultTimezone, gpxMaxDays)
	if err != nil {
		text := l.T("gpx.bad_range")
		switch {
		case errors.Is(err, errGPXOrder):
			text = l.T("gpx.bad_order")
		case errors.Is(err, errGPXTooLong):
			text = l.T("gpx.too_long", gpxMaxDays)
		}
		t.sendMarkup(ctx, msg.Chat.ID, text, cancelKeyboard(l, "gpx:cancel"))
		return
	}

	t.clearPending(ctx, user.TgID)
	t.sendGPX(ctx, msg.Chat.ID, user, from, to)
}

var gpxRangeRe = regexp.MustCompile(
	`^(\d{2}\.\d{2}\.\d{4}|\d{4}-\d{2}-\d{2})\s+(\d{1,2}:\d{2})\s*[-–—]\s*` +
		`(?:(\d{2}\.\d{2}\.\d{4}|\d{4}-\d{2}-\d{2})\s+)?(\d{1,2}:\d{2})$`)

func parseGPXRange(text string, loc *time.Location, maxDays int) (time.Time, time.Time, error) {
	m := gpxRangeRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return time.Time{}, time.Time{}, errGPXFormat
	}

	from, ok := parseGPXMoment(m[1], m[2], loc)
	if !ok {
		return time.Time{}, time.Time{}, errGPXFormat
	}
	endDate := m[3]
	if endDate == "" {
		endDate = m[1]
	}
	to, ok := parseGPXMoment(endDate, m[4], loc)
	if !ok {
		return time.Time{}, time.Time{}, errGPXFormat
	}

	if !to.After(from) {
		return time.Time{}, time.Time{}, errGPXOrder
	}
	if to.Sub(from) > time.Duration(maxDays)*24*time.Hour {
		return time.Time{}, time.Time{}, errGPXTooLong
	}
	return from, to, nil
}

func parseGPXMoment(date, clock string, loc *time.Location) (time.Time, bool) {
	layout := "02.01.2006 15:04"
	if strings.Contains(date, "-") {
		layout = "2006-01-02 15:04"
	}
	if len(clock) == 4 {
		clock = "0" + clock
	}
	parsed, err := time.ParseInLocation(layout, date+" "+clock, loc)
	return parsed, err == nil
}

func (t *Bot) sendGPX(ctx context.Context, chatID any, user db.User, from, to time.Time) {
	l := t.loc(user)
	points, err := t.db.LocationsBetween(ctx, user.TgID, from.Unix(), to.Unix(), gpxMaxPoints+1)
	if err != nil {
		t.logger.Error("gpx: load points failed", "tg_id", user.TgID, "err", err)
		t.sendMarkup(ctx, chatID, l.T("gpx.failed"), gpxNewKeyboard(l))
		return
	}

	loc := t.cfg.DefaultTimezone
	if len(points) == 0 {
		t.sendMarkup(ctx, chatID,
			l.T("gpx.empty", gpxLocal(from), gpxLocal(to), esc(loc.String())),
			gpxNewKeyboard(l))
		return
	}

	truncated := len(points) > gpxMaxPoints
	if truncated {
		points = points[:gpxMaxPoints]
	}

	// a few MB at most, no temp file needed
	var buf bytes.Buffer
	segments, err := writeGPX(&buf, points, from, to, loc, t.cfg.TrackerMaxSpeed)
	if err != nil {
		t.logger.Error("gpx: build failed", "tg_id", user.TgID, "err", err)
		t.sendMarkup(ctx, chatID, l.T("gpx.failed"), gpxNewKeyboard(l))
		return
	}

	first, last := points[0], points[len(points)-1]
	caption := l.T("gpx.caption",
		gpxLocal(from), gpxLocal(to), esc(loc.String()),
		gpxUTC(from), gpxUTC(to),
		len(points),
		gpxLocal(time.Unix(first.Timestamp, 0).In(loc)), gpxUTC(time.Unix(first.Timestamp, 0)),
		gpxLocal(time.Unix(last.Timestamp, 0).In(loc)), gpxUTC(time.Unix(last.Timestamp, 0)),
		gpxViewerURL,
	)
	if truncated {
		caption += l.T("gpx.truncated", gpxMaxPoints)
	}
	if segments > 1 {
		caption += l.T("gpx.jumps", segments, int(t.cfg.TrackerMaxSpeed))
	}

	if _, err := t.api.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:      chatID,
		Document:    &models.InputFileUpload{Filename: gpxFileName(from, to), Data: &buf},
		Caption:     caption,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: gpxNewKeyboard(l),
	}); err != nil {
		t.logger.Warn("gpx: send document failed", "tg_id", user.TgID, "err", err)
		t.sendMarkup(ctx, chatID, l.T("gpx.failed"), gpxNewKeyboard(l))
	}
}

func gpxLocal(at time.Time) string {
	return at.Format("02.01.2006 15:04")
}

func gpxUTC(at time.Time) string {
	return at.UTC().Format("02.01.2006 15:04")
}

func gpxFileName(from, to time.Time) string {
	end := to.Format("15-04")
	if from.Format("2006-01-02") != to.Format("2006-01-02") {
		end = to.Format("2006-01-02_15-04")
	}
	return "track_" + from.Format("2006-01-02_15-04") + "_to_" + end + ".gpx"
}

type gpxDoc struct {
	XMLName  xml.Name `xml:"gpx"`
	Version  string   `xml:"version,attr"`
	Creator  string   `xml:"creator,attr"`
	XMLNS    string   `xml:"xmlns,attr"`
	Metadata gpxMeta  `xml:"metadata"`
	Track    gpxTrack `xml:"trk"`
}

type gpxMeta struct {
	Name string `xml:"name"`
	Time string `xml:"time"`
}

type gpxTrack struct {
	Name     string       `xml:"name"`
	Segments []gpxSegment `xml:"trkseg"`
}

type gpxSegment struct {
	Points []gpxPoint `xml:"trkpt"`
}

// strings, not floats: encoding/xml may print 1e-05, which is not a valid xsd:decimal
type gpxPoint struct {
	Lat  string  `xml:"lat,attr"`
	Lon  string  `xml:"lon,attr"`
	Ele  *string `xml:"ele,omitempty"`
	Time string  `xml:"time"`
	Name string  `xml:"name"`
	Desc string  `xml:"desc"`
	Src  string  `xml:"src,omitempty"`
}

const gpxTimeLayout = "2006-01-02T15:04:05Z"

// a new trkseg starts at every jump between chains, so viewers do not draw a line across the city
func writeGPX(w io.Writer, points []db.Location, from, to time.Time, loc *time.Location, maxKmh float64) (int, error) {
	name := gpxLocal(from) + " - " + gpxLocal(to) + " " + loc.String()
	doc := gpxDoc{
		Version:  "1.1",
		Creator:  "telegram-immich-drop",
		XMLNS:    "http://www.topografix.com/GPX/1/1",
		Metadata: gpxMeta{Name: name, Time: time.Now().UTC().Format(gpxTimeLayout)},
		Track:    gpxTrack{Name: name},
	}

	ids, chains := geo.Chains(trackPoints(points), maxKmh)
	for i, p := range points {
		at := time.Unix(p.Timestamp, 0)
		pt := gpxPoint{
			Lat:  formatCoord(p.Lat),
			Lon:  formatCoord(p.Lon),
			Time: at.UTC().Format(gpxTimeLayout),
			Name: at.In(loc).Format("15:04:05"),
			Desc: gpxDesc(p, loc, ids[i], chains),
			Src:  p.Source,
		}
		if p.Altitude != nil {
			ele := strconv.FormatFloat(*p.Altitude, 'f', 1, 64)
			pt.Ele = &ele
		}
		if i == 0 || ids[i] != ids[i-1] {
			doc.Track.Segments = append(doc.Track.Segments, gpxSegment{})
		}
		seg := &doc.Track.Segments[len(doc.Track.Segments)-1]
		seg.Points = append(seg.Points, pt)
	}

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return 0, fmt.Errorf("gpx: write header: %w", err)
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return 0, fmt.Errorf("gpx: encode: %w", err)
	}
	return len(doc.Track.Segments), nil
}

func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', 7, 64)
}

func gpxDesc(p db.Location, loc *time.Location, chain, chains int) string {
	at := time.Unix(p.Timestamp, 0)
	parts := []string{
		"local " + at.In(loc).Format("2006-01-02 15:04:05") + " " + loc.String(),
	}
	if chains > 1 {
		parts = append(parts, fmt.Sprintf("track %d of %d", chain+1, chains))
	}
	if p.TzName != "" && p.TzName != loc.String() {
		if zone := loadZone(p.TzName); zone != nil {
			parts = append(parts, "at point "+at.In(zone).Format("15:04:05")+" "+p.TzName)
		}
	}
	parts = append(parts, "source "+p.Source)
	if p.Accuracy != nil {
		parts = append(parts, "accuracy "+strconv.FormatFloat(*p.Accuracy, 'f', 0, 64)+" m")
	}
	if p.Speed != nil {
		parts = append(parts, "speed "+strconv.FormatFloat(*p.Speed, 'f', 1, 64)+" km/h")
	}
	if p.Altitude != nil {
		parts = append(parts, "alt "+strconv.FormatFloat(*p.Altitude, 'f', 0, 64)+" m")
	}
	if p.Attrs != "" {
		parts = append(parts, p.Attrs)
	}
	return strings.Join(parts, " | ")
}
