package immich

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

type Album struct {
	ID         string `json:"id"`
	AlbumName  string `json:"albumName"`
	AssetCount int    `json:"assetCount"`
	Shared     bool   `json:"shared"`
}

func (c *Client) ListAlbums(ctx context.Context) ([]Album, error) {
	var owned []Album
	if err := c.doJSON(ctx, http.MethodGet, "/api/albums", nil, &owned); err != nil {
		return nil, err
	}

	var shared []Album
	if err := c.doJSON(ctx, http.MethodGet, "/api/albums?shared=true", nil, &shared); err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
			return nil, err
		}
	}

	seen := make(map[string]struct{}, len(owned)+len(shared))
	result := make([]Album, 0, len(owned)+len(shared))
	for _, list := range [][]Album{owned, shared} {
		for _, a := range list {
			if _, ok := seen[a.ID]; ok {
				continue
			}
			seen[a.ID] = struct{}{}
			result = append(result, a)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].AlbumName) < strings.ToLower(result[j].AlbumName)
	})
	return result, nil
}

func (c *Client) CreateAlbum(ctx context.Context, name string, assetIDs []string) (Album, error) {
	payload := map[string]any{"albumName": name}
	if len(assetIDs) > 0 {
		payload["assetIds"] = assetIDs
	}

	// no retry: if the response got lost the album may already exist and a second post makes a twin
	var album Album
	if err := c.doJSONOnce(ctx, http.MethodPost, "/api/albums", payload, &album); err != nil {
		return Album{}, err
	}
	if album.ID == "" {
		return Album{}, fmt.Errorf("immich: create album: empty id in response")
	}
	return album, nil
}

func (c *Client) AddToAlbum(ctx context.Context, albumID string, assetIDs []string) error {
	if albumID == "" || len(assetIDs) == 0 {
		return nil
	}
	// album id comes from callback data, which a client can forge
	path := "/api/albums/" + url.PathEscape(albumID) + "/assets"
	return c.doJSON(ctx, http.MethodPut, path, map[string]any{"ids": assetIDs}, nil)
}

func (c *Client) RemoveFromAlbum(ctx context.Context, albumID string, assetIDs []string) error {
	if albumID == "" || len(assetIDs) == 0 {
		return nil
	}
	path := "/api/albums/" + url.PathEscape(albumID) + "/assets"
	return c.doJSON(ctx, http.MethodDelete, path, map[string]any{"ids": assetIDs}, nil)
}

func AlbumLink(publicURL, albumID string) string {
	if publicURL == "" || albumID == "" {
		return ""
	}
	return strings.TrimRight(publicURL, "/") + "/albums/" + albumID
}
