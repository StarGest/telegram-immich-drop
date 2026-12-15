package immich

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/geo"
)

func searchBounds(lat, lon float64, meters int) []string {
	const rad = math.Pi / 180
	angle := float64(meters) / 6371000
	south, north := max(-90, lat-angle/rad), min(90, lat+angle/rad)
	box := func(w, e float64) string {
		return fmt.Sprintf("%f,%f,%f,%f", math.Floor(w*1e6)/1e6, math.Floor(south*1e6)/1e6, math.Ceil(e*1e6)/1e6, math.Ceil(north*1e6)/1e6)
	}
	if south == -90 || north == 90 {
		return []string{box(-180, 180)}
	}
	delta := math.Asin(math.Sin(angle)/math.Cos(lat*rad)) / rad
	west, east := lon-delta, lon+delta
	if west < -180 {
		return []string{box(west+360, 180), box(-180, east)}
	}
	if east > 180 {
		return []string{box(west, 180), box(-180, east-360)}
	}
	return []string{box(west, east)}
}

type timelineBucket struct {
	ID, OwnerID, Visibility []string
	Latitude, Longitude     []*float64
	IsImage, IsTrashed      []bool
	FileCreatedAt           []string
}

type nearbyPhoto struct {
	id       string
	distance float64
	taken    time.Time
}

func (c *Client) NearbyPhotos(ctx context.Context, owner string, lat, lon float64, meters int) ([]string, error) {
	if owner == "" {
		info, err := c.ValidateKey(ctx)
		if err != nil {
			return nil, err
		}
		owner = info.ID
	}
	if owner == "" || math.Abs(lat) > 90 || math.Abs(lon) > 180 || meters <= 0 {
		return nil, fmt.Errorf("invalid nearby search")
	}
	photos := make([]nearbyPhoto, 0)
	seen := make(map[string]bool)
	for _, bbox := range searchBounds(lat, lon, meters) {
		q := url.Values{"bbox": {bbox}, "visibility": {"timeline"}, "isTrashed": {"false"}, "withPartners": {"false"}, "userId": {owner}}
		var buckets []struct{ TimeBucket string }
		if err := c.doJSON(ctx, http.MethodGet, "/api/timeline/buckets?"+q.Encode(), nil, &buckets); err != nil {
			return nil, err
		}
		q.Set("withCoordinates", "true")
		for _, b := range buckets {
			date := b.TimeBucket
			if len(date) == len(time.DateOnly) {
				date += "T00:00:00.000Z"
			}
			q.Set("timeBucket", date)
			var data timelineBucket
			if err := c.doJSON(ctx, http.MethodGet, "/api/timeline/bucket?"+q.Encode(), nil, &data); err != nil {
				return nil, err
			}
			// timeline returns parallel arrays, missing columns must not shift coordinates between photos
			n := len(data.ID)
			if len(data.IsImage) != n || len(data.IsTrashed) != n || len(data.Visibility) != n || len(data.OwnerID) != n || len(data.Latitude) != n || len(data.Longitude) != n || len(data.FileCreatedAt) != n {
				return nil, fmt.Errorf("incomplete timeline bucket")
			}
			for i, id := range data.ID {
				if id == "" || seen[id] || !data.IsImage[i] || data.IsTrashed[i] || data.Visibility[i] != "timeline" || data.OwnerID[i] != owner || data.Latitude[i] == nil || data.Longitude[i] == nil {
					continue
				}
				d := geo.Distance(lat, lon, *data.Latitude[i], *data.Longitude[i])
				if d > float64(meters) {
					continue
				}
				seen[id] = true
				// some immich versions omit the zone, dates only break distance ties
				taken, err := time.Parse(time.RFC3339Nano, data.FileCreatedAt[i])
				if err != nil {
					taken, _ = time.Parse("2006-01-02T15:04:05", data.FileCreatedAt[i])
				}
				photos = append(photos, nearbyPhoto{id, d, taken})
			}
		}
	}
	slices.SortFunc(photos, func(a, b nearbyPhoto) int {
		if d := cmp.Compare(a.distance, b.distance); d != 0 {
			return d
		}
		if d := b.taken.Compare(a.taken); d != 0 {
			return d
		}
		return cmp.Compare(a.id, b.id)
	})
	ids := make([]string, len(photos))
	for i, p := range photos {
		ids[i] = p.id
	}
	return ids, nil
}
