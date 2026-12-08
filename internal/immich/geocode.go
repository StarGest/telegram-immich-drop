package immich

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (c *Client) ReverseGeocode(ctx context.Context, lat, lon float64) (string, error) {
	var resp []struct {
		City    *string `json:"city"`
		State   *string `json:"state"`
		Country *string `json:"country"`
	}
	path := fmt.Sprintf("/api/map/reverse-geocode?lat=%.6f&lon=%.6f", lat, lon)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return "", err
	}
	if len(resp) == 0 {
		return "", nil
	}

	var parts []string
	for _, p := range []*string{resp[0].City, resp[0].State, resp[0].Country} {
		if p == nil {
			continue
		}
		name := strings.TrimSpace(*p)
		if name == "" || (len(parts) > 0 && parts[len(parts)-1] == name) {
			continue
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", "), nil
}

type Place struct {
	Name      string
	Admin1    string
	Admin2    string
	Latitude  float64
	Longitude float64
}

func (c *Client) SearchPlaces(ctx context.Context, query string) ([]Place, error) {
	var resp []struct {
		Name      string  `json:"name"`
		Admin1    string  `json:"admin1name"`
		Admin2    string  `json:"admin2name"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	}
	path := "/api/search/places?name=" + url.QueryEscape(query)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	places := make([]Place, 0, len(resp))
	for _, p := range resp {
		places = append(places, Place{
			Name: p.Name, Admin1: p.Admin1, Admin2: p.Admin2,
			Latitude: p.Latitude, Longitude: p.Longitude,
		})
	}
	return places, nil
}

func (p Place) DisplayName() string {
	parts := []string{p.Name}
	for _, part := range []string{p.Admin1, p.Admin2} {
		if part == "" || (len(parts) > 0 && parts[len(parts)-1] == part) {
			continue
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
