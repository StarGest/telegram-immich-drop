package telegram

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
)

func TestParseGPXRange(t *testing.T) {
	msk, _ := time.LoadLocation("Europe/Moscow")

	cases := []struct {
		in       string
		from, to string
		err      error
	}{
		{"08.12.2026 14:00 - 15:30", "2026-12-08 14:00", "2026-12-08 15:30", nil},
		{"2026-12-08 14:00 - 15:30", "2026-12-08 14:00", "2026-12-08 15:30", nil},
		{"2026-12-08 9:05-10:00", "2026-12-08 09:05", "2026-12-08 10:00", nil},
		{"07.12.2026 22:00 - 08.12.2026 02:00", "2026-12-07 22:00", "2026-12-08 02:00", nil},
		{"2026-12-07 22:00 — 2026-12-08 02:00", "2026-12-07 22:00", "2026-12-08 02:00", nil},
		{"08.12.2026 14:00", "", "", errGPXFormat},
		{"08.12.2026 15:30 - 14:00", "", "", errGPXOrder},
		{"01.01.2026 00:00 - 01.03.2026 00:00", "", "", errGPXTooLong},
		{"32.12.2026 14:00 - 15:00", "", "", errGPXFormat},
		{"вчера", "", "", errGPXFormat},
	}

	for _, c := range cases {
		from, to, err := parseGPXRange(c.in, msk, 31)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%q: err = %v, want %v", c.in, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got := from.Format("2006-01-02 15:04"); got != c.from {
			t.Errorf("%q: from = %s, want %s", c.in, got, c.from)
		}
		if got := to.Format("2006-01-02 15:04"); got != c.to {
			t.Errorf("%q: to = %s, want %s", c.in, got, c.to)
		}
		if from.Location() != msk {
			t.Errorf("%q: zone = %s", c.in, from.Location())
		}
	}
}

func TestWriteGPX(t *testing.T) {
	msk, _ := time.LoadLocation("Europe/Moscow")
	acc, alt, speed := 12.0, 150.5, 4.2
	points := []db.Location{
		{Source: "traccar", Timestamp: 1765195200, TzName: "Europe/Moscow", Lat: 55.75, Lon: 0.00001,
			Accuracy: &acc, Altitude: &alt, Speed: &speed, Attrs: "batt=80 <x>"},
		{Source: "telegram", Timestamp: 1765195260, TzName: "Asia/Tokyo", Lat: -33.5, Lon: 151.2},
	}

	var buf bytes.Buffer
	from := time.Unix(1765195000, 0).In(msk)
	if _, err := writeGPX(&buf, points, from, from.Add(time.Hour), msk, 0); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	var doc struct {
		Version string `xml:"version,attr"`
		Points  []struct {
			Lat  string  `xml:"lat,attr"`
			Lon  string  `xml:"lon,attr"`
			Ele  *string `xml:"ele"`
			Time string  `xml:"time"`
			Desc string  `xml:"desc"`
		} `xml:"trk>trkseg>trkpt"`
	}
	if err := xml.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("invalid xml: %v\n%s", err, out)
	}
	if doc.Version != "1.1" || !strings.Contains(out, `xmlns="http://www.topografix.com/GPX/1/1"`) {
		t.Errorf("not gpx 1.1:\n%s", out)
	}
	if len(doc.Points) != 2 {
		t.Fatalf("points = %d", len(doc.Points))
	}
	p := doc.Points[0]
	if p.Lon != "0.0000100" || strings.Contains(out, "e-05") {
		t.Errorf("lon = %q", p.Lon)
	}
	if p.Time != "2025-12-08T12:00:00Z" {
		t.Errorf("time = %q", p.Time)
	}
	if p.Ele == nil || *p.Ele != "150.5" {
		t.Errorf("ele = %v", p.Ele)
	}
	for _, want := range []string{"accuracy 12 m", "speed 4.2 km/h", "source traccar", "batt=80 <x>"} {
		if !strings.Contains(p.Desc, want) {
			t.Errorf("desc %q lacks %q", p.Desc, want)
		}
	}
	if doc.Points[1].Ele != nil {
		t.Error("ele must be omitted when unknown")
	}
	if !strings.Contains(doc.Points[1].Desc, "Asia/Tokyo") {
		t.Errorf("desc %q lacks point zone", doc.Points[1].Desc)
	}
}

func TestWriteGPXSplitsJumps(t *testing.T) {
	msk, _ := time.LoadLocation("Europe/Moscow")
	at := int64(1765195200)
	points := []db.Location{
		{Source: "traccar", Timestamp: at, Lat: 55.600, Lon: 37.70},
		{Source: "traccar", Timestamp: at + 60, Lat: 55.601, Lon: 37.70},
		{Source: "traccar", Timestamp: at + 90, Lat: 55.800, Lon: 37.30},
		{Source: "traccar", Timestamp: at + 150, Lat: 55.602, Lon: 37.70},
	}

	var buf bytes.Buffer
	from := time.Unix(at, 0).In(msk)
	segments, err := writeGPX(&buf, points, from, from.Add(time.Hour), msk, 250)
	if err != nil {
		t.Fatal(err)
	}
	if segments != 3 || strings.Count(buf.String(), "<trkseg>") != 3 {
		t.Errorf("segments = %d\n%s", segments, buf.String())
	}
	if !strings.Contains(buf.String(), "track 2 of 2") {
		t.Errorf("spoofed point is not marked:\n%s", buf.String())
	}
}

func TestGPXFileName(t *testing.T) {
	msk, _ := time.LoadLocation("Europe/Moscow")
	from := time.Date(2026, 12, 8, 14, 0, 0, 0, msk)
	if got := gpxFileName(from, from.Add(90*time.Minute)); got != "track_2026-12-08_14-00_to_15-30.gpx" {
		t.Errorf("same day: %s", got)
	}
	if got := gpxFileName(from, from.Add(12*time.Hour)); got != "track_2026-12-08_14-00_to_2026-12-09_02-00.gpx" {
		t.Errorf("two days: %s", got)
	}
}
