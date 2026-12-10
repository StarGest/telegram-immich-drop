package immich

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"time"

	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

type Person struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	BirthDate  *string `json:"birthDate"`
	IsHidden   bool    `json:"isHidden"`
	IsFavorite bool    `json:"isFavorite"`
}

type PersonAsset struct {
	ID            string `json:"id"`
	Type          string `json:"type"`
	FileCreatedAt string `json:"fileCreatedAt"`
	LocalDateTime string `json:"localDateTime"`
	IsTrashed     bool   `json:"isTrashed"`
}

func (a PersonAsset) Taken() (time.Time, bool) {
	for _, raw := range []string{a.LocalDateTime, a.FileCreatedAt} {
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

type AssetFace struct {
	ID          string  `json:"id"`
	X1          float64 `json:"boundingBoxX1"`
	Y1          float64 `json:"boundingBoxY1"`
	X2          float64 `json:"boundingBoxX2"`
	Y2          float64 `json:"boundingBoxY2"`
	ImageWidth  int     `json:"imageWidth"`
	ImageHeight int     `json:"imageHeight"`
	Person      *struct {
		ID string `json:"id"`
	} `json:"person"`
}

func (f AssetFace) Area() float64 {
	return (f.X2 - f.X1) * (f.Y2 - f.Y1)
}

// PersonPatch leaves nil fields alone, ClearBirthDate sends an explicit null
type PersonPatch struct {
	Name               *string
	BirthDate          *string
	ClearBirthDate     bool
	IsHidden           *bool
	FeatureFaceAssetID *string
}

func (p PersonPatch) body() map[string]any {
	m := map[string]any{}
	if p.Name != nil {
		m["name"] = *p.Name
	}
	if p.BirthDate != nil {
		m["birthDate"] = *p.BirthDate
	}
	if p.ClearBirthDate {
		m["birthDate"] = nil
	}
	if p.IsHidden != nil {
		m["isHidden"] = *p.IsHidden
	}
	if p.FeatureFaceAssetID != nil {
		m["featureFaceAssetId"] = *p.FeatureFaceAssetID
	}
	return m
}

const maxPeoplePages = 20

// People returns everybody including hidden ones, immich keeps the order: named first, then by photo count
func (c *Client) People(ctx context.Context) ([]Person, error) {
	var all []Person
	for page := 1; page <= maxPeoplePages; page++ {
		var resp struct {
			People      []Person `json:"people"`
			HasNextPage bool     `json:"hasNextPage"`
		}
		path := fmt.Sprintf("/api/people?withHidden=true&size=1000&page=%d", page)
		if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, fmt.Errorf("immich people: %w", err)
		}
		all = append(all, resp.People...)
		if !resp.HasNextPage || len(resp.People) == 0 {
			break
		}
	}
	return all, nil
}

func (c *Client) PersonAssetCount(ctx context.Context, id string) (int, error) {
	var resp struct {
		Assets int `json:"assets"`
	}
	path := "/api/people/" + url.PathEscape(id) + "/statistics"
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return 0, fmt.Errorf("immich person stats: %w", err)
	}
	return resp.Assets, nil
}

// PersonAssets pages through the photos of one person, newest first.
// it is a read only search, the personIds query field is deprecated so the filter is used
func (c *Client) PersonAssets(ctx context.Context, id, cursor string, size int) ([]PersonAsset, string, error) {
	body := map[string]any{
		"filter":  map[string]any{"personIds": map[string]any{"any": []string{id}}},
		"orderBy": map[string]any{"field": "fileCreatedAt", "direction": "desc"},
		"size":    size,
	}
	if cursor != "" {
		body["cursor"] = cursor
	}

	// a page of videos only would look like an empty person, so read on until something is found
	var items []PersonAsset
	for range 5 {
		var resp struct {
			Assets struct {
				Items      []PersonAsset `json:"items"`
				NextCursor *string       `json:"nextCursor"`
			} `json:"assets"`
		}
		if err := c.doJSON(ctx, http.MethodPost, "/api/search/metadata", body, &resp); err != nil {
			return nil, "", fmt.Errorf("immich person assets: %w", err)
		}
		for _, a := range resp.Assets.Items {
			if a.Type == "IMAGE" && !a.IsTrashed {
				items = append(items, a)
			}
		}

		cursor = ""
		if resp.Assets.NextCursor != nil {
			cursor = *resp.Assets.NextCursor
		}
		if len(items) > 0 || cursor == "" {
			break
		}
		body["cursor"] = cursor
	}
	return items, cursor, nil
}

// the query field is named id but it takes an asset id
func (c *Client) AssetFaces(ctx context.Context, assetID string) ([]AssetFace, error) {
	var faces []AssetFace
	path := "/api/faces?id=" + url.QueryEscape(assetID)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &faces); err != nil {
		return nil, fmt.Errorf("immich faces: %w", err)
	}
	return faces, nil
}

// FaceOf picks the biggest face of the person on the asset
func (c *Client) FaceOf(ctx context.Context, assetID, personID string) (AssetFace, bool, error) {
	faces, err := c.AssetFaces(ctx, assetID)
	if err != nil {
		return AssetFace{}, false, err
	}
	var best AssetFace
	found := false
	for _, f := range faces {
		if f.Person == nil || f.Person.ID != personID {
			continue
		}
		if !found || f.Area() > best.Area() {
			best, found = f, true
		}
	}
	return best, found, nil
}

func (c *Client) UpdatePerson(ctx context.Context, id string, p PersonPatch) (Person, error) {
	var out Person
	path := "/api/people/" + url.PathEscape(id)
	if err := c.doJSON(ctx, http.MethodPut, path, p.body(), &out); err != nil {
		return Person{}, fmt.Errorf("immich update person: %w", err)
	}
	return out, nil
}

var errMergeFailed = errors.New("immich: merge refused")

// MergePeople folds source into target, the first id keeps its name and birth date
func (c *Client) MergePeople(ctx context.Context, targetID, sourceID string) error {
	var res []struct {
		ID      string `json:"id"`
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	body := map[string]any{"ids": []string{targetID, sourceID}}
	if err := c.doJSONOnce(ctx, http.MethodPost, "/api/people/merge", body, &res); err != nil {
		return fmt.Errorf("immich merge people: %w", err)
	}
	for _, r := range res {
		if !r.Success {
			return fmt.Errorf("%w: %s %s", errMergeFailed, r.ID, r.Error)
		}
	}
	return nil
}

// PersonThumbnail is the current cover of the person, the api has no other way to tell which photo it is
func (c *Client) PersonThumbnail(ctx context.Context, personID string) (image.Image, error) {
	path := "/api/people/" + url.PathEscape(personID) + "/thumbnail"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("immich person thumbnail: %w", err)
	}
	req.Header.Set("x-api-key", c.apiKey)
	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, fmt.Errorf("immich person thumbnail: %w", err)
	}
	return decodeImage(resp, "immich person thumbnail")
}

// PreviewImage decodes the asset preview straight from the response, no file in between
func (c *Client) PreviewImage(ctx context.Context, assetID string) (image.Image, error) {
	resp, err := c.OpenAsset(ctx, assetID, VariantPreview, http.Header{})
	if err != nil {
		return nil, err
	}
	return decodeImage(resp, "immich preview")
}

func decodeImage(resp *http.Response, what string) (image.Image, error) {
	defer func() {
		// decode stops before EOF, drain a bit so the connection can be reused
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: status %d", what, resp.StatusCode)
	}
	img, _, err := image.Decode(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: decode: %w", what, err)
	}
	return img, nil
}
