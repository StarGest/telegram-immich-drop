package immich

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type SearchAsset struct {
	ID               string
	Type             string
	OriginalFileName string
	LocalDateTime    string
	FileCreatedAt    string
	IsFavorite       bool
	IsTrashed        bool
	MimeType         string
	Width            int
	Height           int
	DurationMs       int
	// original size, only with WithExif
	FileSize int64
}

func (a SearchAsset) CreatedAt() (time.Time, bool) {
	for _, raw := range []string{a.LocalDateTime, a.FileCreatedAt} {
		if raw == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z07:00"} {
			if parsed, err := time.Parse(layout, raw); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

type SmartSearchParams struct {
	Query    string
	Size     int
	Page     int
	WithExif bool
}

type SearchPage struct {
	Items   []SearchAsset
	Total   int
	HasNext bool
}

func (c *Client) SmartSearch(ctx context.Context, query string, size, page int) ([]SearchAsset, int, error) {
	res, err := c.SmartSearchPage(ctx, SmartSearchParams{Query: query, Size: size, Page: page})
	if err != nil {
		return nil, 0, err
	}
	return res.Items, res.Total, nil
}

func (c *Client) SmartSearchPage(ctx context.Context, p SmartSearchParams) (SearchPage, error) {
	if p.Size <= 0 {
		p.Size = 10
	}

	body := map[string]any{"query": p.Query, "size": p.Size}
	if p.Page > 0 {
		body["page"] = p.Page
	}
	if p.WithExif {
		body["withExif"] = true
	}

	type apiAsset struct {
		ID               string `json:"id"`
		Type             string `json:"type"`
		OriginalFileName string `json:"originalFileName"`
		OriginalMimeType string `json:"originalMimeType"`
		LocalDateTime    string `json:"localDateTime"`
		FileCreatedAt    string `json:"fileCreatedAt"`
		IsFavorite       bool   `json:"isFavorite"`
		IsTrashed        bool   `json:"isTrashed"`
		Width            *int   `json:"width"`
		Height           *int   `json:"height"`
		Duration         *int   `json:"duration"`
		ExifInfo         *struct {
			FileSize *int64 `json:"fileSizeInByte"`
		} `json:"exifInfo"`
	}

	var resp struct {
		Assets struct {
			Items    []apiAsset `json:"items"`
			Total    int        `json:"total"`
			NextPage *string    `json:"nextPage"`
		} `json:"assets"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/search/smart", body, &resp); err != nil {
		return SearchPage{}, err
	}

	res := SearchPage{
		Items:   make([]SearchAsset, 0, len(resp.Assets.Items)),
		Total:   resp.Assets.Total,
		HasNext: resp.Assets.NextPage != nil && *resp.Assets.NextPage != "",
	}
	for _, item := range resp.Assets.Items {
		a := SearchAsset{
			ID:               item.ID,
			Type:             item.Type,
			OriginalFileName: item.OriginalFileName,
			MimeType:         item.OriginalMimeType,
			LocalDateTime:    item.LocalDateTime,
			FileCreatedAt:    item.FileCreatedAt,
			IsFavorite:       item.IsFavorite,
			IsTrashed:        item.IsTrashed,
		}
		if item.Width != nil {
			a.Width = *item.Width
		}
		if item.Height != nil {
			a.Height = *item.Height
		}
		if item.Duration != nil {
			a.DurationMs = *item.Duration
		}
		if item.ExifInfo != nil && item.ExifInfo.FileSize != nil {
			a.FileSize = *item.ExifInfo.FileSize
		}
		res.Items = append(res.Items, a)
	}
	return res, nil
}

func (c *Client) DownloadThumbnail(ctx context.Context, assetID string, dst io.Writer) error {
	path := "/api/assets/" + url.PathEscape(assetID) + "/thumbnail?size=preview"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("immich: new request: %w", err)
	}
	req.Header.Set("x-api-key", c.apiKey)

	resp, err := c.json.Do(req)
	if err != nil {
		return fmt.Errorf("immich: GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		apiErr := &APIError{StatusCode: resp.StatusCode, Message: errorMessage(raw)}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w: %s", ErrUnauthorized, apiErr.Message)
		}
		return apiErr
	}

	const maxThumbnail = 12 << 20
	n, err := io.Copy(dst, io.LimitReader(resp.Body, maxThumbnail+1))
	if err != nil {
		return fmt.Errorf("immich: read thumbnail: %w", err)
	}
	if n == 0 || n > maxThumbnail {
		return fmt.Errorf("invalid thumbnail size: %d", n)
	}
	return nil
}

func AssetLink(publicURL, assetID string) string {
	if publicURL == "" || assetID == "" {
		return ""
	}
	return publicURL + "/photos/" + url.PathEscape(assetID)
}
