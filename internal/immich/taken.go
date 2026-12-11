package immich

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// the part of an asset that tells where and when it was shot
type AssetExif struct {
	ID       string
	Lat      *float64
	Lon      *float64
	TakenAt  time.Time
	TimeZone string
	Trashed  bool
}

func (a AssetExif) HasGeo() bool {
	return a.Lat != nil && a.Lon != nil && (*a.Lat != 0 || *a.Lon != 0)
}

type apiExifAsset struct {
	ID        string `json:"id"`
	IsTrashed bool   `json:"isTrashed"`
	ExifInfo  *struct {
		Latitude         *float64 `json:"latitude"`
		Longitude        *float64 `json:"longitude"`
		DateTimeOriginal *string  `json:"dateTimeOriginal"`
		TimeZone         *string  `json:"timeZone"`
	} `json:"exifInfo"`
	FileCreatedAt string `json:"fileCreatedAt"`
}

func (a apiExifAsset) convert() AssetExif {
	out := AssetExif{ID: a.ID, Trashed: a.IsTrashed}
	raw := a.FileCreatedAt
	if a.ExifInfo != nil {
		out.Lat, out.Lon = a.ExifInfo.Latitude, a.ExifInfo.Longitude
		if a.ExifInfo.TimeZone != nil {
			out.TimeZone = *a.ExifInfo.TimeZone
		}
		if a.ExifInfo.DateTimeOriginal != nil && *a.ExifInfo.DateTimeOriginal != "" {
			raw = *a.ExifInfo.DateTimeOriginal
		}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			out.TakenAt = t
			break
		}
	}
	return out
}

func (c *Client) AssetExif(ctx context.Context, id string) (AssetExif, error) {
	var resp apiExifAsset
	if err := c.doJSON(ctx, http.MethodGet, "/api/assets/"+url.PathEscape(id), nil, &resp); err != nil {
		return AssetExif{}, err
	}
	return resp.convert(), nil
}

const (
	searchTakenPage  = 1000
	searchTakenPages = 5
)

// assets shot between from and to; stops after a few pages, a window with thousands of shots is not a place to look in
func (c *Client) SearchTaken(ctx context.Context, from, to time.Time) ([]AssetExif, error) {
	var out []AssetExif
	for page := 1; page <= searchTakenPages; page++ {
		body := map[string]any{
			"takenAfter":  from.UTC().Format(time.RFC3339),
			"takenBefore": to.UTC().Format(time.RFC3339),
			"withExif":    true,
			"size":        searchTakenPage,
			"page":        page,
		}
		var resp struct {
			Assets struct {
				Items    []apiExifAsset `json:"items"`
				NextPage *string        `json:"nextPage"`
			} `json:"assets"`
		}
		if err := c.doJSON(ctx, http.MethodPost, "/api/search/metadata", body, &resp); err != nil {
			return out, fmt.Errorf("immich search taken: %w", err)
		}
		for _, item := range resp.Assets.Items {
			if a := item.convert(); !a.Trashed {
				out = append(out, a)
			}
		}
		if resp.Assets.NextPage == nil || *resp.Assets.NextPage == "" {
			break
		}
	}
	return out, nil
}
