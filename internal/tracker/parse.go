package tracker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type protocol string

const (
	protocolOwnTracks protocol = "owntracks"
	protocolTraccar   protocol = "traccar"
)

const maxBodyBytes = 1 << 20

var (
	errNoCoordinates = errors.New("tracker: no valid coordinates")
	errBodyTooLarge  = errors.New("tracker: request body too large")
	errBadPayload    = errors.New("tracker: invalid payload")
)

type point struct {
	Lat       float64
	Lon       float64
	Timestamp int64
	Accuracy  *float64
	Altitude  *float64
	// km/h
	Speed *float64
	Attrs string
}

func detectAndParse(r *http.Request, serverNow time.Time) (protocol, []point, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("tracker: read body: %w", err)
	}
	if len(body) > maxBodyBytes {
		return "", nil, errBodyTooLarge
	}

	if isJSONPayload(r, body) {
		points, err := parseOwnTracks(body, serverNow)
		return protocolOwnTracks, points, err
	}

	points, err := parseTraccar(r, body, serverNow)
	return protocolTraccar, points, err
}

func isJSONPayload(r *http.Request, body []byte) bool {
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		return true
	}
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
}

type ownTracksMessage struct {
	Type string       `json:"_type"`
	Lat  *float64     `json:"lat"`
	Lon  *float64     `json:"lon"`
	Tst  *json.Number `json:"tst"`
	Acc  *float64     `json:"acc"`
	Alt  *float64     `json:"alt"`
	Vel  *float64     `json:"vel"`
	Conn string       `json:"conn"`
	T    string       `json:"t"`
	M    *int         `json:"m"`
	Batt *int         `json:"batt"`
}

func parseOwnTracks(body []byte, serverNow time.Time) ([]point, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, errBadPayload
	}

	var messages []ownTracksMessage
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &messages); err != nil {
			return nil, fmt.Errorf("%w: %v", errBadPayload, err)
		}
	} else {
		var single ownTracksMessage
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, fmt.Errorf("%w: %v", errBadPayload, err)
		}
		messages = append(messages, single)
	}

	points := make([]point, 0, len(messages))
	for _, m := range messages {
		if m.Type != "location" || m.Lat == nil || m.Lon == nil {
			continue
		}
		if !validCoords(*m.Lat, *m.Lon) {
			continue
		}

		ts := serverNow.Unix()
		if m.Tst != nil {
			if parsed, ok := parseUnixValue(m.Tst.String()); ok {
				ts = parsed
			}
		}

		points = append(points, point{
			Lat:       *m.Lat,
			Lon:       *m.Lon,
			Timestamp: ts,
			Accuracy:  validAccuracy(m.Acc),
			Altitude:  m.Alt,
			Speed:     m.Vel,
			Attrs:     ownTracksAttrs(m),
		})
	}

	return points, nil
}

func parseTraccar(r *http.Request, body []byte, serverNow time.Time) ([]point, error) {
	if r.Body != nil {
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("%w: %v", errBadPayload, err)
	}

	form := r.Form
	lat, hasLat := parseFloat(form.Get("lat"))
	lon, hasLon := parseFloat(form.Get("lon"))
	if !hasLat || !hasLon || !validCoords(lat, lon) {
		return nil, errNoCoordinates
	}

	ts := serverNow.Unix()
	if parsed, ok := parseTimestamp(form.Get("timestamp")); ok {
		ts = parsed
	}

	accuracy := parseOptionalFloat(form.Get("accuracy"))
	if accuracy == nil {
		if hdop := parseOptionalFloat(form.Get("hdop")); hdop != nil {
			meters := *hdop * 5
			accuracy = &meters
		}
	}

	var speed *float64
	if knots := parseOptionalFloat(form.Get("speed")); knots != nil {
		// osmand protocol sends knots
		kmh := *knots * 1.852
		speed = &kmh
	}

	return []point{{
		Lat:       lat,
		Lon:       lon,
		Timestamp: ts,
		Accuracy:  validAccuracy(accuracy),
		Altitude:  parseOptionalFloat(form.Get("altitude")),
		Speed:     speed,
		Attrs:     formAttrs(form),
	}}, nil
}

const maxAttrsLen = 300

// everything the client sent besides the parsed fields; id is the device id, not needed
func formAttrs(form map[string][]string) string {
	skip := map[string]bool{"lat": true, "lon": true, "timestamp": true, "id": true,
		"accuracy": true, "altitude": true, "speed": true}
	keys := make([]string, 0, len(form))
	for k := range form {
		if !skip[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+strings.Join(form[k], ","))
	}
	return truncateAttrs(strings.Join(parts, " "))
}

func ownTracksAttrs(m ownTracksMessage) string {
	var parts []string
	if m.Conn != "" {
		parts = append(parts, "conn="+m.Conn)
	}
	if m.T != "" {
		parts = append(parts, "t="+m.T)
	}
	if m.M != nil {
		parts = append(parts, "m="+strconv.Itoa(*m.M))
	}
	if m.Batt != nil {
		parts = append(parts, "batt="+strconv.Itoa(*m.Batt))
	}
	return truncateAttrs(strings.Join(parts, " "))
}

func truncateAttrs(s string) string {
	if len(s) > maxAttrsLen {
		return s[:maxAttrsLen]
	}
	return s
}

func parseTimestamp(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if ts, ok := parseUnixValue(raw); ok {
		return ts, true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.Unix(), true
	}
	return 0, false
}

func parseUnixValue(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}

	if whole, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return normalizeUnix(whole), true
	}
	if frac, err := strconv.ParseFloat(raw, 64); err == nil {
		if math.IsNaN(frac) || math.IsInf(frac, 0) {
			return 0, false
		}
		return normalizeUnix(int64(frac)), true
	}
	return 0, false
}

func normalizeUnix(ts int64) int64 {
	if ts > 1e11 {
		return ts / 1000
	}
	return ts
}

func parseFloat(raw string) (float64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseOptionalFloat(raw string) *float64 {
	if v, ok := parseFloat(raw); ok {
		return &v
	}
	return nil
}

func validCoords(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) {
		return false
	}
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func validAccuracy(acc *float64) *float64 {
	if acc == nil {
		return nil
	}
	if *acc < 0 || math.IsNaN(*acc) || math.IsInf(*acc, 0) {
		return nil
	}
	return acc
}
