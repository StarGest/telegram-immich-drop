package immich

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type SharedLink struct {
	ID            string     `json:"id"`
	Key           string     `json:"key"`
	Slug          *string    `json:"slug"`
	Description   *string    `json:"description"`
	Password      *string    `json:"password"`
	ExpiresAt     *time.Time `json:"expiresAt"`
	AllowUpload   bool       `json:"allowUpload"`
	AllowDownload bool       `json:"allowDownload"`
	ShowMetadata  bool       `json:"showMetadata"`
	Album         *struct {
		ID string `json:"id"`
	} `json:"album"`
}

// immich rejects a taken slug with a bare 400
var ErrSlugTaken = errors.New("immich: slug taken")

func (l SharedLink) URL(base string) string {
	if base == "" {
		return ""
	}
	base = strings.TrimRight(base, "/")
	if l.Slug != nil && *l.Slug != "" {
		return base + "/s/" + url.PathEscape(*l.Slug)
	}
	return base + "/share/" + l.Key
}

func (c *Client) AlbumLinks(ctx context.Context, albumID string) ([]SharedLink, error) {
	var links []SharedLink
	path := "/api/shared-links?albumId=" + url.QueryEscape(albumID)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &links); err != nil {
		return nil, err
	}
	return links, nil
}

func (c *Client) SharedLink(ctx context.Context, id string) (SharedLink, error) {
	var link SharedLink
	if err := c.doJSON(ctx, http.MethodGet, "/api/shared-links/"+url.PathEscape(id), nil, &link); err != nil {
		return SharedLink{}, err
	}
	return link, nil
}

// every flag is sent: immich turns upload on when the field is missing
func (c *Client) CreateAlbumLink(ctx context.Context, albumID string, l SharedLink) (SharedLink, error) {
	payload := linkPayload(l, nil)
	payload["type"] = "ALBUM"
	payload["albumId"] = albumID

	var out SharedLink
	if err := c.doJSONOnce(ctx, http.MethodPost, "/api/shared-links", payload, &out); err != nil {
		return SharedLink{}, slugErr(err, l)
	}
	return out, nil
}

// the whole link goes every time: a patch without slug drops it.
// password nil keeps the current one, an empty one removes it
func (c *Client) UpdateSharedLink(ctx context.Context, l SharedLink, password *string) (SharedLink, error) {
	var out SharedLink
	if err := c.doJSON(ctx, http.MethodPatch, "/api/shared-links/"+url.PathEscape(l.ID), linkPayload(l, password), &out); err != nil {
		return SharedLink{}, slugErr(err, l)
	}
	return out, nil
}

func (c *Client) DeleteSharedLink(ctx context.Context, id string) error {
	return c.doJSONOnce(ctx, http.MethodDelete, "/api/shared-links/"+url.PathEscape(id), nil, nil)
}

func linkPayload(l SharedLink, password *string) map[string]any {
	p := map[string]any{
		"allowUpload":   l.AllowUpload,
		"allowDownload": l.AllowDownload,
		"showMetadata":  l.ShowMetadata,
		"slug":          l.Slug,
		"description":   l.Description,
		"expiresAt":     nil,
	}
	if l.ExpiresAt != nil {
		p["expiresAt"] = l.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if password != nil {
		p["password"] = nil
		if *password != "" {
			p["password"] = *password
		}
	}
	return p
}

func slugErr(err error, l SharedLink) error {
	var apiErr *APIError
	if l.Slug != nil && *l.Slug != "" && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest {
		return ErrSlugTaken
	}
	return err
}

// the public address set in immich admin settings, empty when not set
func (c *Client) ExternalDomain(ctx context.Context) (string, error) {
	var cfg struct {
		ExternalDomain string `json:"externalDomain"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/server/config", nil, &cfg); err != nil {
		return "", err
	}
	return strings.TrimRight(cfg.ExternalDomain, "/"), nil
}

type Notification struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Data      struct {
		AlbumID string `json:"albumId"`
	} `json:"data"`
}

// read ones too: a user may clear the bell in the web before the bot polls
func (c *Client) AlbumInvites(ctx context.Context) ([]Notification, error) {
	var out []Notification
	if err := c.doJSON(ctx, http.MethodGet, "/api/notifications?type=AlbumInvite", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
