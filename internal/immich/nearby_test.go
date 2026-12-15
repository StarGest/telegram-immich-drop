package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestNearbyPhotos(t *testing.T) {
	bucket := timelineBucket{}
	for i, id := range []string{"far", "old", "new", "corner", "video", "archive", "trash", "partner", "null", "new"} {
		lat, lon := 0.0, 0.0
		switch id {
		case "far":
			lat = .0008
		case "corner":
			lat, lon = .0008, .0008
		}
		bucket.ID = append(bucket.ID, id)
		bucket.IsImage = append(bucket.IsImage, id != "video")
		bucket.IsTrashed = append(bucket.IsTrashed, id == "trash")
		owner, vis := "me", "timeline"
		if id == "archive" {
			vis = "archive"
		}
		if id == "partner" {
			owner = "other"
		}
		bucket.Visibility = append(bucket.Visibility, vis)
		bucket.OwnerID = append(bucket.OwnerID, owner)
		bucket.Latitude = append(bucket.Latitude, &lat)
		bucket.Longitude = append(bucket.Longitude, &lon)
		if id == "null" {
			bucket.Latitude[i] = nil
		}
		stamp := time.Unix(int64(i), 0).UTC().Format(time.RFC3339)
		if id == "new" {
			stamp = "1970-01-01T00:00:02.123"
		}
		bucket.FileCreatedAt = append(bucket.FileCreatedAt, stamp)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("bbox") != "-0.000900,-0.000900,0.000900,0.000900" || q.Get("withPartners") != "false" || q.Get("visibility") != "timeline" {
			t.Errorf("request %s", r.URL)
		}
		if r.URL.Path == "/api/timeline/buckets" {
			fmt.Fprint(w, `[{"timeBucket":"2025-02-01"}]`)
			return
		}
		if r.URL.Path != "/api/timeline/bucket" || q.Get("timeBucket") != "2025-02-01T00:00:00.000Z" || q.Get("withCoordinates") != "true" {
			t.Errorf("bucket %s", r.URL)
		}
		_ = json.NewEncoder(w).Encode(bucket)
	}))
	defer srv.Close()
	ids, err := New(srv.URL, testLogger()).WithKey("test").NearbyPhotos(context.Background(), "me", 0, 0, 100)
	if err != nil || !slices.Equal(ids, []string{"new", "old", "far"}) {
		t.Fatalf("photos %v: %v", ids, err)
	}
}

func TestSearchBounds(t *testing.T) {
	if len(searchBounds(0, 179.9999, 100)) != 2 || len(searchBounds(0, -179.9999, 100)) != 2 {
		t.Fatal("antimeridian")
	}
	if got := searchBounds(90, 0, 100); !slices.Equal(got, []string{"-180.000000,89.999100,180.000000,90.000000"}) {
		t.Fatal(got)
	}
}
