package exif

import (
	"testing"
	"time"
)

func TestParseImageWithOffsetAndGPS(t *testing.T) {
	raw := `[{"DateTimeOriginal":"2023:11:14 22:13:20","OffsetTimeOriginal":"+03:00",
	          "GPSLatitude":55.75,"GPSLongitude":37.61,
	          "MIMEType":"image/jpeg","FileTypeExtension":"jpg"}]`

	meta, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}

	if meta.DateTimeOriginal == nil {
		t.Fatal("DateTimeOriginal is nil")
	}
	want := time.Date(2023, 11, 14, 22, 13, 20, 0, time.FixedZone("+03:00", 3*3600))
	if !meta.DateTimeOriginal.Equal(want) {
		t.Errorf("DateTimeOriginal = %v, want %v", meta.DateTimeOriginal, want)
	}
	if _, offset := meta.DateTimeOriginal.Zone(); offset != 3*3600 {
		t.Errorf("offset = %d, want 10800", offset)
	}
	if meta.NaiveLocal != "" {
		t.Errorf("NaiveLocal must be empty when offset is known, got %q", meta.NaiveLocal)
	}
	if meta.GPS == nil || meta.GPS.Lat != 55.75 || meta.GPS.Lon != 37.61 {
		t.Errorf("GPS = %+v", meta.GPS)
	}
	if meta.MIME != "image/jpeg" || meta.Extension != "jpg" {
		t.Errorf("mime=%q ext=%q", meta.MIME, meta.Extension)
	}
}

func TestParseImageNaive(t *testing.T) {
	raw := `[{"DateTimeOriginal":"2023:11:14 22:13:20","MIMEType":"image/heic","FileTypeExtension":"heic"}]`

	meta, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if meta.DateTimeOriginal != nil {
		t.Error("DateTimeOriginal must be nil without offset")
	}
	if meta.NaiveLocal != "2023:11:14 22:13:20" {
		t.Errorf("NaiveLocal = %q", meta.NaiveLocal)
	}
	if meta.Extension != "heic" {
		t.Errorf("Extension = %q", meta.Extension)
	}
}

func TestParseVideoCreateDateIsUTC(t *testing.T) {
	raw := `[{"CreateDate":"2023:11:14 19:13:20","MIMEType":"video/mp4","FileTypeExtension":"mp4"}]`

	meta, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if meta.CreateDateUTC == nil {
		t.Fatal("CreateDateUTC is nil")
	}
	want := time.Date(2023, 11, 14, 19, 13, 20, 0, time.UTC)
	if !meta.CreateDateUTC.Equal(want) {
		t.Errorf("CreateDateUTC = %v, want %v", meta.CreateDateUTC, want)
	}
	if meta.NaiveLocal != "" {
		t.Errorf("video must not produce naive local time, got %q", meta.NaiveLocal)
	}
}

func TestParseVideoWithOffset(t *testing.T) {
	raw := `[{"DateTimeOriginal":"2023:11:14 22:13:20","OffsetTimeOriginal":"+03:00",
	          "MIMEType":"video/quicktime","FileTypeExtension":"mov"}]`

	meta, err := parseOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if meta.DateTimeOriginal == nil {
		t.Fatal("DateTimeOriginal is nil")
	}
	if _, offset := meta.DateTimeOriginal.Zone(); offset != 3*3600 {
		t.Errorf("offset = %d, want 10800", offset)
	}
}

func TestParseEmptyOutput(t *testing.T) {
	meta, err := parseOutput([]byte(`[]`))
	if err != nil {
		t.Fatalf("parseOutput: %v", err)
	}
	if meta.DateTimeOriginal != nil || meta.CreateDateUTC != nil || meta.NaiveLocal != "" || meta.GPS != nil {
		t.Errorf("expected empty metadata, got %+v", meta)
	}
}

func TestParseBrokenOutput(t *testing.T) {
	if _, err := parseOutput([]byte(`{`)); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseOffset(t *testing.T) {
	cases := []struct {
		in     string
		wantOK bool
		offset int
	}{
		{"+03:00", true, 3 * 3600},
		{"-05:30", true, -(5*3600 + 30*60)},
		{"Z", true, 0},
		{"", false, 0},
		{"garbage", false, 0},
	}
	for _, c := range cases {
		loc := parseOffset(c.in)
		if c.wantOK != (loc != nil) {
			t.Errorf("parseOffset(%q) nil = %v, want %v", c.in, loc == nil, !c.wantOK)
			continue
		}
		if loc == nil {
			continue
		}
		_, offset := time.Now().In(loc).Zone()
		if offset != c.offset {
			t.Errorf("parseOffset(%q) offset = %d, want %d", c.in, offset, c.offset)
		}
	}
}

func TestParseExifTimeWithSubsecond(t *testing.T) {
	got, ok := parseExifTime("2023:11:14 22:13:20.123", time.UTC)
	if !ok {
		t.Fatal("parseExifTime failed")
	}
	want := time.Date(2023, 11, 14, 22, 13, 20, 123_000_000, time.UTC)
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
