package telegram

import (
	"slices"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/db"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
)

func TestTrackerWindowOptions(t *testing.T) {
	opts := trackerWindowOptions()

	want := []int{10, 20, 30, 40, 50, 60, 90, 120, 150, 180, 210, 240, 270, 300, 330, 360}
	if !slices.Equal(opts, want) {
		t.Fatalf("trackerWindowOptions() = %v, want %v", opts, want)
	}
	if !slices.IsSorted(opts) {
		t.Error("options must be sorted")
	}
	for i := 1; i < len(opts); i++ {
		if opts[i] == opts[i-1] {
			t.Errorf("duplicate option %d", opts[i])
		}
	}
}

func TestGeoWindowOptions(t *testing.T) {
	opts := geoWindowOptions()

	want := []int{
		1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12,
		14, 16, 18, 20, 22, 24,
		27, 30, 33, 36, 39, 42, 45, 48,
	}
	if !slices.Equal(opts, want) {
		t.Fatalf("geoWindowOptions() = %v, want %v", opts, want)
	}
	if !slices.IsSorted(opts) {
		t.Error("options must be sorted")
	}
	if !slices.Contains(opts, 12) {
		t.Error("default geo window must be selectable")
	}
}

func TestWindowLabel(t *testing.T) {
	cases := map[int]string{
		10:  "10 мин",
		50:  "50 мин",
		60:  "1 ч",
		90:  "1 ч 30 мин",
		120: "2 ч",
		330: "5 ч 30 мин",
		360: "6 ч",
	}
	for minutes, want := range cases {
		if got := windowLabel(i18n.Default(), minutes); got != want {
			t.Errorf("windowLabel(%d) = %q, want %q", minutes, got, want)
		}
	}
}

func TestTrackerWindowOfDefault(t *testing.T) {
	if got := trackerWindowOf(db.User{}, 45*time.Minute); got != 45 {
		t.Errorf("unset tracker window = %d, want the env default 45", got)
	}
	if got := trackerWindowOf(db.User{TrackerWindowMinutes: 30}, 45*time.Minute); got != 30 {
		t.Errorf("stored tracker window = %d, want 30", got)
	}
	if got := geoWindowOf(db.User{}, 48*time.Hour); got != 48 {
		t.Errorf("unset geo window = %d, want the env default 48", got)
	}
	if got := geoWindowOf(db.User{GeoWindowHours: 12}, 48*time.Hour); got != 12 {
		t.Errorf("stored geo window = %d, want 12", got)
	}
	if !slices.Contains(trackerWindowOptions(), 120) || !slices.Contains(geoWindowOptions(), 12) {
		t.Error("config defaults must be selectable")
	}
}
