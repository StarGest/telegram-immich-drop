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
	ID          string      `json:"id"`
	AlbumName   string      `json:"albumName"`
	Description string      `json:"description"`
	AssetCount  int         `json:"assetCount"`
	Shared      bool        `json:"shared"`
	AlbumUsers  []AlbumUser `json:"albumUsers"`
}

const (
	RoleOwner  = "owner"
	RoleEditor = "editor"
	RoleViewer = "viewer"
)

type AlbumUser struct {
	Role string   `json:"role"`
	User UserInfo `json:"user"`
}

// immich 3.x lists the owner among albumUsers with role owner
func (a Album) Owner() (UserInfo, bool) {
	for _, u := range a.AlbumUsers {
		if u.Role == RoleOwner {
			return u.User, true
		}
	}
	return UserInfo{}, false
}

func (a Album) Members() []AlbumUser {
	out := make([]AlbumUser, 0, len(a.AlbumUsers))
	for _, u := range a.AlbumUsers {
		if u.Role != RoleOwner {
			out = append(out, u)
		}
	}
	return out
}

func (c *Client) ListAlbums(ctx context.Context) ([]Album, error) {
	var owned []Album
	if err := c.doJSON(ctx, http.MethodGet, "/api/albums", nil, &owned); err != nil {
		return nil, err
	}

	var shared []Album
	if err := c.doJSON(ctx, http.MethodGet, "/api/albums?isShared=true", nil, &shared); err != nil {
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

func (c *Client) CreateAlbum(ctx context.Context, name, description string, assetIDs []string) (Album, error) {
	payload := map[string]any{"albumName": name}
	if description != "" {
		payload["description"] = description
	}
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

func albumPath(id string) string {
	return "/api/albums/" + url.PathEscape(id)
}

func (c *Client) GetAlbum(ctx context.Context, id string) (Album, error) {
	var album Album
	if err := c.doJSON(ctx, http.MethodGet, albumPath(id)+"?withoutAssets=true", nil, &album); err != nil {
		return Album{}, err
	}
	return album, nil
}

// nil leaves the field as is, an empty description clears it
func (c *Client) UpdateAlbum(ctx context.Context, id string, name, description *string) error {
	payload := map[string]any{}
	if name != nil {
		payload["albumName"] = *name
	}
	if description != nil {
		payload["description"] = *description
	}
	return c.doJSON(ctx, http.MethodPatch, albumPath(id), payload, nil)
}

// assets stay in the library, only the album goes
func (c *Client) DeleteAlbum(ctx context.Context, id string) error {
	return c.doJSONOnce(ctx, http.MethodDelete, albumPath(id), nil, nil)
}

func (c *Client) AddAlbumUser(ctx context.Context, albumID, userID, role string) error {
	payload := map[string]any{"albumUsers": []map[string]string{{"userId": userID, "role": role}}}
	return c.doJSON(ctx, http.MethodPut, albumPath(albumID)+"/users", payload, nil)
}

func (c *Client) SetAlbumUserRole(ctx context.Context, albumID, userID, role string) error {
	path := albumPath(albumID) + "/user/" + url.PathEscape(userID)
	return c.doJSON(ctx, http.MethodPut, path, map[string]string{"role": role}, nil)
}

func (c *Client) RemoveAlbumUser(ctx context.Context, albumID, userID string) error {
	path := albumPath(albumID) + "/user/" + url.PathEscape(userID)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// every user of the server, the key owner included
func (c *Client) ListUsers(ctx context.Context) ([]UserInfo, error) {
	var users []UserInfo
	if err := c.doJSON(ctx, http.MethodGet, "/api/users", nil, &users); err != nil {
		return nil, err
	}
	sort.Slice(users, func(i, j int) bool {
		return strings.ToLower(users[i].DisplayName()) < strings.ToLower(users[j].DisplayName())
	})
	return users, nil
}

func AlbumLink(publicURL, albumID string) string {
	if publicURL == "" || albumID == "" {
		return ""
	}
	return strings.TrimRight(publicURL, "/") + "/albums/" + albumID
}
