package immich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

type UserInfo struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

func (u UserInfo) DisplayName() string {
	if strings.TrimSpace(u.Name) != "" {
		return u.Name
	}
	return u.Email
}

func (c *Client) ValidateKey(ctx context.Context) (UserInfo, error) {
	var user UserInfo
	if err := c.doJSON(ctx, http.MethodGet, "/api/users/me", nil, &user); err != nil {
		return UserInfo{}, err
	}
	return user, nil
}

type UploadRequest struct {
	Filename   string
	MIME       string
	CreatedAt  time.Time
	ModifiedAt time.Time
	File       io.Reader
}

type UploadResult struct {
	AssetID   string `json:"id"`
	Status    string `json:"status"`
	Duplicate bool
}

func (c *Client) UploadAsset(ctx context.Context, up UploadRequest) (UploadResult, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)

	writeErr := make(chan error, 1)
	go func() {
		err := writeUpload(mw, up)
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
		writeErr <- err
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/assets", pr)
	if err != nil {
		pr.CloseWithError(err)
		<-writeErr
		return UploadResult{}, fmt.Errorf("immich: new upload request: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.upload.Do(req)
	if err != nil {
		pr.CloseWithError(err)
		<-writeErr
		return UploadResult{}, fmt.Errorf("immich: upload: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := <-writeErr; err != nil && resp.StatusCode < 400 {
		return UploadResult{}, fmt.Errorf("immich: write upload body: %w", err)
	}
	if readErr != nil {
		return UploadResult{}, fmt.Errorf("immich: read upload response: %w", readErr)
	}

	if resp.StatusCode >= 400 {
		apiErr := &APIError{StatusCode: resp.StatusCode, Message: errorMessage(raw)}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return UploadResult{}, fmt.Errorf("%w: %s", ErrUnauthorized, apiErr.Message)
		}
		return UploadResult{}, apiErr
	}

	var result UploadResult
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			return UploadResult{}, fmt.Errorf("immich: decode upload response: %w", err)
		}
	}
	result.Duplicate = resp.StatusCode == http.StatusOK || result.Status == "duplicate"
	if result.AssetID == "" {
		return UploadResult{}, fmt.Errorf("immich: upload response without asset id")
	}
	return result, nil
}

func writeUpload(mw *multipart.Writer, up UploadRequest) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition",
		fmt.Sprintf(`form-data; name="assetData"; filename="%s"`, escapeQuotes(up.Filename)))
	if up.MIME != "" {
		header.Set("Content-Type", up.MIME)
	} else {
		header.Set("Content-Type", "application/octet-stream")
	}

	part, err := mw.CreatePart(header)
	if err != nil {
		return fmt.Errorf("create assetData part: %w", err)
	}
	if _, err := io.Copy(part, up.File); err != nil {
		return fmt.Errorf("copy assetData: %w", err)
	}

	// no deviceAssetId/deviceId: current api spec has neither, dedup is by checksum
	fields := [][2]string{
		{"filename", up.Filename},
		{"fileCreatedAt", up.CreatedAt.Format(time.RFC3339)},
		{"fileModifiedAt", up.ModifiedAt.Format(time.RFC3339)},
	}
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return fmt.Errorf("write field %s: %w", f[0], err)
		}
	}
	return nil
}

func escapeQuotes(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

type AssetPatch struct {
	IDs              []string
	DateTimeOriginal *time.Time
	Latitude         *float64
	Longitude        *float64
	Description      *string
}

func (c *Client) UpdateAssets(ctx context.Context, patch AssetPatch) error {
	if len(patch.IDs) == 0 {
		return nil
	}

	payload := map[string]any{"ids": patch.IDs}
	if patch.DateTimeOriginal != nil {
		payload["dateTimeOriginal"] = patch.DateTimeOriginal.Format(time.RFC3339)
	}
	if patch.Latitude != nil {
		payload["latitude"] = *patch.Latitude
	}
	if patch.Longitude != nil {
		payload["longitude"] = *patch.Longitude
	}
	if patch.Description != nil {
		payload["description"] = *patch.Description
	}

	return c.doJSON(ctx, http.MethodPut, "/api/assets", payload, nil)
}

func (c *Client) LinkLivePhoto(ctx context.Context, photoID, videoID string) error {
	if photoID == "" || videoID == "" {
		return errors.New("immich: live photo: empty ids")
	}
	payload := map[string]any{"livePhotoVideoId": videoID}
	return c.doJSON(ctx, http.MethodPut, "/api/assets/"+url.PathEscape(photoID), payload, nil)
}

func (c *Client) DeleteAssets(ctx context.Context, ids []string, force bool) error {
	if len(ids) == 0 {
		return nil
	}
	payload := map[string]any{"ids": ids, "force": force}
	return c.doJSON(ctx, http.MethodDelete, "/api/assets", payload, nil)
}

func (c *Client) RestoreAssets(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return c.doJSON(ctx, http.MethodPost, "/api/trash/restore/assets", map[string]any{"ids": ids}, nil)
}
