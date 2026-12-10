package immich

import (
	"context"
	"errors"
	"net/http"
)

var ErrUnsupportedFeature = errors.New("immich: unsupported feature")

var RequiredPermissions = []string{
	"asset.upload",
	"asset.update",
	"asset.delete",
	"asset.read",
	"asset.view",
	"asset.download",
	"album.read",
	"album.create",
	"album.update",
	"album.delete",
	"album.share",
	"albumAsset.create",
	"albumAsset.delete",
	"albumUser.create",
	"albumUser.update",
	"albumUser.delete",
	"sharedLink.create",
	"sharedLink.read",
	"sharedLink.update",
	"sharedLink.delete",
	"notification.read",
	"map.search",
	"user.read",
	"person.read",
	"person.update",
	"person.merge",
	"person.statistics",
	"face.read",
}

func (c *Client) APIKeyPermissions(ctx context.Context) ([]string, error) {
	var resp struct {
		Permissions []string `json:"permissions"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/api-keys/me", nil, &resp); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, ErrUnsupportedFeature
		}
		return nil, err
	}
	return resp.Permissions, nil
}

func MissingPermissions(have []string) []string {
	if len(have) == 0 {
		return nil
	}

	set := make(map[string]struct{}, len(have))
	for _, p := range have {
		if p == "all" {
			return nil
		}
		set[p] = struct{}{}
	}

	var missing []string
	for _, p := range RequiredPermissions {
		if _, ok := set[p]; !ok {
			missing = append(missing, p)
		}
	}
	return missing
}
