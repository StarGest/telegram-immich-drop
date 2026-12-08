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

func (c *Client) SmartSearch(ctx context.Context, query string, size, page int) ([]SearchAsset, int, error) {
	if size <= 0 {
		size = 10
	}

	body := map[string]any{"query": query, "size": size}
	if page > 0 {
		body["page"] = page
	}

	type apiAsset struct {
		ID               string `json:"id"`
		Type             string `json:"type"`
		OriginalFileName string `json:"originalFileName"`
		LocalDateTime    string `json:"localDateTime"`
		FileCreatedAt    string `json:"fileCreatedAt"`
		IsFavorite       bool   `json:"isFavorite"`
	}

	var resp struct {
		Assets struct {
			Items []apiAsset `json:"items"`
			Total int        `json:"total"`
		} `json:"assets"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/search/smart", body, &resp); err != nil {
		return nil, 0, err
	}

	assets := make([]SearchAsset, 0, len(resp.Assets.Items))
	for _, item := range resp.Assets.Items {
		assets = append(assets, SearchAsset{
			ID:               item.ID,
			Type:             item.Type,
			OriginalFileName: item.OriginalFileName,
			LocalDateTime:    item.LocalDateTime,
			FileCreatedAt:    item.FileCreatedAt,
			IsFavorite:       item.IsFavorite,
		})
	}
	return assets, resp.Assets.Total, nil
}

func (c *Client) DownloadThumbnail(ctx context.Context, assetID string) ([]byte, error) {
	path := "/api/assets/" + url.PathEscape(assetID) + "/thumbnail?size=preview"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("immich: new request: %w", err)
	}
	req.Header.Set("x-api-key", c.apiKey)

	resp, err := c.json.Do(req)
	if err != nil {
		return nil, fmt.Errorf("immich: GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		apiErr := &APIError{StatusCode: resp.StatusCode, Message: errorMessage(raw)}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("%w: %s", ErrUnauthorized, apiErr.Message)
		}
		return nil, apiErr
	}

	const maxThumbnail = 12 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbnail))
	if err != nil {
		return nil, fmt.Errorf("immich: read thumbnail: %w", err)
	}
	return data, nil
}

func AssetLink(publicURL, assetID string) string {
	if publicURL == "" || assetID == "" {
		return ""
	}
	return publicURL + "/photos/" + url.PathEscape(assetID)
}
