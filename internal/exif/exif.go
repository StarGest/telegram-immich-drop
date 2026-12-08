package exif

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type GPS struct {
	Lat float64
	Lon float64
}

type Metadata struct {
	DateTimeOriginal *time.Time
	NaiveLocal       string
	CreateDateUTC    *time.Time
	GPS              *GPS
	MIME             string
	Extension        string
}

const (
	layoutExif       = "2006:01:02 15:04:05"
	layoutExifMicro  = "2006:01:02 15:04:05.999999999"
	exiftoolTimeout  = 60 * time.Second
	maxOutputBytes   = 1 << 20
	exiftoolNotFound = "exiftool"
)

func Read(ctx context.Context, path string) (Metadata, error) {
	ctx, cancel := context.WithTimeout(ctx, exiftoolTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, exiftoolNotFound,
		"-j", "-n", "-api", "QuickTimeUTC=1",
		"-DateTimeOriginal", "-CreateDate",
		"-OffsetTimeOriginal", "-OffsetTime",
		"-GPSLatitude", "-GPSLongitude",
		"-MIMEType", "-FileTypeExtension",
		"--", path,
	)

	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return Metadata{}, fmt.Errorf("exif: exiftool timeout after %s: %w", exiftoolTimeout, ctx.Err())
		}
		return Metadata{}, fmt.Errorf("exif: exiftool: %w", err)
	}
	if len(out) > maxOutputBytes {
		return Metadata{}, fmt.Errorf("exif: exiftool output too large")
	}

	meta, err := parseOutput(out)
	if err != nil {
		return Metadata{}, err
	}
	return meta, nil
}

type rawMetadata struct {
	DateTimeOriginal   string   `json:"DateTimeOriginal"`
	CreateDate         string   `json:"CreateDate"`
	OffsetTimeOriginal string   `json:"OffsetTimeOriginal"`
	OffsetTime         string   `json:"OffsetTime"`
	GPSLatitude        *float64 `json:"GPSLatitude"`
	GPSLongitude       *float64 `json:"GPSLongitude"`
	MIMEType           string   `json:"MIMEType"`
	FileTypeExtension  string   `json:"FileTypeExtension"`
}

func parseOutput(data []byte) (Metadata, error) {
	var items []rawMetadata
	if err := json.Unmarshal(data, &items); err != nil {
		return Metadata{}, fmt.Errorf("exif: decode output: %w", err)
	}
	if len(items) == 0 {
		return Metadata{}, nil
	}
	return build(items[0]), nil
}

func build(raw rawMetadata) Metadata {
	meta := Metadata{
		MIME:      strings.ToLower(raw.MIMEType),
		Extension: strings.ToLower(strings.TrimSpace(raw.FileTypeExtension)),
	}

	if raw.GPSLatitude != nil && raw.GPSLongitude != nil {
		meta.GPS = &GPS{Lat: *raw.GPSLatitude, Lon: *raw.GPSLongitude}
	}

	isVideo := strings.HasPrefix(meta.MIME, "video/")

	if raw.DateTimeOriginal != "" {
		if offset := parseOffset(raw.OffsetTimeOriginal); offset != nil {
			if t, ok := parseExifTime(raw.DateTimeOriginal, offset); ok {
				meta.DateTimeOriginal = &t
				return meta
			}
		}
		if isVideo {
			if t, ok := parseExifTime(raw.DateTimeOriginal, time.UTC); ok {
				meta.CreateDateUTC = &t
				return meta
			}
		}
		meta.NaiveLocal = raw.DateTimeOriginal
		return meta
	}

	if raw.CreateDate == "" {
		return meta
	}

	offset := parseOffset(raw.OffsetTime)
	switch {
	case isVideo:
		if t, ok := parseExifTime(raw.CreateDate, time.UTC); ok {
			meta.CreateDateUTC = &t
		}
	case offset != nil:
		if t, ok := parseExifTime(raw.CreateDate, offset); ok {
			meta.DateTimeOriginal = &t
		}
	default:
		meta.NaiveLocal = raw.CreateDate
	}

	return meta
}

func parseExifTime(raw string, loc *time.Location) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{layoutExif, layoutExifMicro} {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseOffset(raw string) *time.Location {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if raw == "Z" || raw == "z" {
		return time.UTC
	}
	t, err := time.Parse("-07:00", raw)
	if err != nil {
		return nil
	}
	_, offset := t.Zone()
	return time.FixedZone(raw, offset)
}
