package tracker

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testNow = time.Unix(1_700_000_000, 0).UTC()

func TestDetectAndParseOwnTracksSingle(t *testing.T) {
	body := `{"_type":"location","lat":55.75,"lon":37.61,"tst":1700000000,"acc":12}`
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	proto, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if proto != protocolOwnTracks {
		t.Fatalf("protocol = %q, want owntracks", proto)
	}
	if len(points) != 1 {
		t.Fatalf("points = %d, want 1", len(points))
	}

	got := points[0]
	if got.Lat != 55.75 || got.Lon != 37.61 {
		t.Errorf("coords = %v,%v", got.Lat, got.Lon)
	}
	if got.Timestamp != 1700000000 {
		t.Errorf("timestamp = %d, want 1700000000", got.Timestamp)
	}
	if got.Accuracy == nil || *got.Accuracy != 12 {
		t.Errorf("accuracy = %v, want 12", got.Accuracy)
	}
}

func TestDetectAndParseOwnTracksArrayIgnoresOtherTypes(t *testing.T) {
	body := `[
		{"_type":"transition","lat":55.75,"lon":37.61,"tst":1700000000},
		{"_type":"location","lat":55.76,"lon":37.62,"tst":1700000100},
		{"_type":"lwt"}
	]`
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(body))

	proto, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if proto != protocolOwnTracks {
		t.Fatalf("protocol = %q", proto)
	}
	if len(points) != 1 {
		t.Fatalf("points = %d, want 1", len(points))
	}
	if points[0].Timestamp != 1700000100 {
		t.Errorf("timestamp = %d", points[0].Timestamp)
	}
}

func TestDetectAndParseOwnTracksWithoutTstUsesServerTime(t *testing.T) {
	body := `{"_type":"location","lat":55.75,"lon":37.61}`
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(body))

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if len(points) != 1 || points[0].Timestamp != testNow.Unix() {
		t.Fatalf("timestamp = %v, want server time", points)
	}
}

func TestDetectAndParseTraccarQuery(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/abc?lat=55.75&lon=37.61&timestamp=1700000000", nil)

	proto, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if proto != protocolTraccar {
		t.Fatalf("protocol = %q, want traccar", proto)
	}
	if len(points) != 1 || points[0].Timestamp != 1700000000 {
		t.Fatalf("points = %+v", points)
	}
}

func TestDetectAndParseTraccarMilliseconds(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/abc?lat=55.75&lon=37.61&timestamp=1700000000123", nil)

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if points[0].Timestamp != 1700000000 {
		t.Errorf("timestamp = %d, want normalized 1700000000", points[0].Timestamp)
	}
}

func TestDetectAndParseTraccarISOAndHdop(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet,
		"/abc?lat=55.75&lon=37.61&timestamp=2023-11-14T22:13:20Z&hdop=2", nil)

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if points[0].Timestamp != 1700000000 {
		t.Errorf("timestamp = %d, want 1700000000", points[0].Timestamp)
	}
	if points[0].Accuracy == nil || *points[0].Accuracy != 10 {
		t.Errorf("accuracy = %v, want hdop*5 = 10", points[0].Accuracy)
	}
}

func TestDetectAndParseTraccarFormPost(t *testing.T) {
	form := "lat=55.75&lon=37.61&timestamp=1700000000&accuracy=8"
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	proto, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if proto != protocolTraccar {
		t.Fatalf("protocol = %q", proto)
	}
	if points[0].Accuracy == nil || *points[0].Accuracy != 8 {
		t.Errorf("accuracy = %v", points[0].Accuracy)
	}
}

func TestDetectAndParseTraccarMissingCoordinates(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/abc?timestamp=1700000000", nil)

	_, _, err := detectAndParse(req, testNow)
	if err != errNoCoordinates {
		t.Fatalf("err = %v, want errNoCoordinates", err)
	}
}

func TestDetectAndParseRejectsInvalidCoords(t *testing.T) {
	body := `{"_type":"location","lat":95,"lon":37.61,"tst":1700000000}`
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(body))

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	if len(points) != 0 {
		t.Fatalf("points = %d, want 0", len(points))
	}
}

func TestDetectAndParseRejectsBrokenJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(`{"_type":`))
	req.Header.Set("Content-Type", "application/json")

	if _, _, err := detectAndParse(req, testNow); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestNormalizeUnix(t *testing.T) {
	cases := []struct {
		in, want int64
	}{
		{1700000000, 1700000000},
		{1700000000123, 1700000000},
		{0, 0},
	}
	for _, c := range cases {
		if got := normalizeUnix(c.in); got != c.want {
			t.Errorf("normalizeUnix(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseTraccarDebugFields(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet,
		"/abc?id=dev1&lat=55.75&lon=37.61&timestamp=1700000000&speed=10&altitude=150&accuracy=8&batt=80&bearing=90", nil)

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	got := points[0]
	if got.Speed == nil || *got.Speed < 18.51 || *got.Speed > 18.53 {
		t.Errorf("speed = %v, want 18.52 km/h", got.Speed)
	}
	if got.Altitude == nil || *got.Altitude != 150 {
		t.Errorf("altitude = %v", got.Altitude)
	}
	if got.Attrs != "batt=80 bearing=90" {
		t.Errorf("attrs = %q", got.Attrs)
	}
}

func TestParseOwnTracksDebugFields(t *testing.T) {
	body := `{"_type":"location","lat":55.75,"lon":37.61,"tst":1700000000,"alt":120,"vel":36,"conn":"w","t":"u","batt":55}`
	req := httptest.NewRequest(http.MethodPost, "/abc", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	_, points, err := detectAndParse(req, testNow)
	if err != nil {
		t.Fatalf("detectAndParse: %v", err)
	}
	got := points[0]
	if got.Speed == nil || *got.Speed != 36 || got.Altitude == nil || *got.Altitude != 120 {
		t.Errorf("speed/alt = %v/%v", got.Speed, got.Altitude)
	}
	if got.Attrs != "conn=w t=u batt=55" {
		t.Errorf("attrs = %q", got.Attrs)
	}
}
