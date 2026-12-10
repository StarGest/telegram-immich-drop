package immich

import (
	"context"
	"fmt"
	"net/http"

	"github.com/StarGest/telegram-immich-drop/internal/medialink"
)

type Variant int

const (
	VariantThumb Variant = iota + 1
	VariantPreview
	VariantVideo
	VariantOriginal
)

// the only paths the media proxy can reach, id is parsed as a uuid first
func variantPath(v Variant, id string) (string, error) {
	switch v {
	case VariantThumb:
		return "/api/assets/" + id + "/thumbnail?size=thumbnail", nil
	case VariantPreview:
		return "/api/assets/" + id + "/thumbnail?size=preview", nil
	case VariantVideo:
		return "/api/assets/" + id + "/video/playback", nil
	case VariantOriginal:
		return "/api/assets/" + id + "/original", nil
	}
	return "", fmt.Errorf("immich: unknown variant %d", v)
}

// caller closes the body and checks the status; only range headers go upstream
func (c *Client) OpenAsset(ctx context.Context, assetID string, v Variant, in http.Header) (*http.Response, error) {
	raw, err := medialink.ParseUUID(assetID)
	if err != nil {
		return nil, fmt.Errorf("immich: asset id: %w", err)
	}
	path, err := variantPath(v, medialink.FormatUUID(raw))
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("immich: new request: %w", err)
	}
	req.Header.Set("x-api-key", c.apiKey)
	for _, h := range []string{"Range", "If-Range"} {
		if v := in.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}

	resp, err := c.stream.Do(req)
	if err != nil {
		// url has no secrets, key sits in a header
		return nil, fmt.Errorf("immich: GET %s: %w", path, err)
	}
	return resp, nil
}
