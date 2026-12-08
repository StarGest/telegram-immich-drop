package geocoder

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const nominatimMinInterval = 1100 * time.Millisecond

type nominatim struct {
	base      string
	userAgent string
	logger    *slog.Logger
	client    *http.Client

	mu   sync.Mutex
	last time.Time
}

func newNominatim(baseURL, userAgent string, logger *slog.Logger) *nominatim {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://nominatim.openstreetmap.org"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &nominatim{
		base:      base,
		userAgent: userAgent,
		logger:    logger,
		client:    &http.Client{Timeout: 15 * time.Second},
	}
}

type nominatimAddress struct {
	HouseNumber   string `json:"house_number"`
	Road          string `json:"road"`
	Neighbourhood string `json:"neighbourhood"`
	Suburb        string `json:"suburb"`
	Village       string `json:"village"`
	Town          string `json:"town"`
	City          string `json:"city"`
	Municipality  string `json:"municipality"`
	County        string `json:"county"`
	State         string `json:"state"`
	Country       string `json:"country"`
	Amenity       string `json:"amenity"`
	Shop          string `json:"shop"`
	Tourism       string `json:"tourism"`
	Leisure       string `json:"leisure"`
}

type nominatimItem struct {
	Name        string           `json:"name"`
	DisplayName string           `json:"display_name"`
	Lat         string           `json:"lat"`
	Lon         string           `json:"lon"`
	Address     nominatimAddress `json:"address"`
}

func (item nominatimItem) toPlace() (Place, bool) {
	lat, errLat := strconv.ParseFloat(item.Lat, 64)
	lon, errLon := strconv.ParseFloat(item.Lon, 64)
	if errLat != nil || errLon != nil {
		return Place{}, false
	}

	name := strings.TrimSpace(item.Name)
	if name == "" {
		addr := item.Address
		switch {
		case addr.HouseNumber != "" && addr.Road != "":
			name = addr.HouseNumber + " " + addr.Road
		case addr.Road != "":
			name = addr.Road
		case addr.Amenity != "":
			name = addr.Amenity
		case addr.Shop != "":
			name = addr.Shop
		case addr.Tourism != "":
			name = addr.Tourism
		case addr.Leisure != "":
			name = addr.Leisure
		default:
			name = firstPart(item.DisplayName)
		}
	}

	addr := item.Address
	admin2 := firstNonEmpty(addr.City, addr.Town, addr.Village, addr.Municipality, addr.County)

	return Place{
		Name:      name,
		Admin1:    strings.TrimSpace(addr.State),
		Admin2:    admin2,
		Latitude:  lat,
		Longitude: lon,
	}, true
}

func firstPart(s string) string {
	if i := strings.Index(s, ","); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func (n *nominatim) Search(ctx context.Context, _, lang, query string) ([]Place, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("format", "jsonv2")
	params.Set("limit", "5")
	params.Set("addressdetails", "1")
	params.Set("accept-language", lang)

	var items []nominatimItem
	if err := n.get(ctx, "/search?"+params.Encode(), &items); err != nil {
		return nil, err
	}

	out := make([]Place, 0, len(items))
	for _, item := range items {
		if place, ok := item.toPlace(); ok {
			out = append(out, place)
		}
	}
	return Unique(out), nil
}

func (n *nominatim) Reverse(ctx context.Context, _, lang string, lat, lon float64) (string, error) {
	params := url.Values{}
	params.Set("lat", strconv.FormatFloat(lat, 'f', 6, 64))
	params.Set("lon", strconv.FormatFloat(lon, 'f', 6, 64))
	params.Set("format", "jsonv2")
	params.Set("addressdetails", "1")
	params.Set("accept-language", lang)

	var item nominatimItem
	if err := n.get(ctx, "/reverse?"+params.Encode(), &item); err != nil {
		return "", err
	}
	return item.reverseName(), nil
}

func (item nominatimItem) reverseName() string {
	addr := item.Address
	parts := []string{
		firstNonEmpty(addr.City, addr.Town, addr.Village, addr.Municipality, addr.County, firstPart(item.DisplayName)),
	}
	for _, part := range []string{addr.State, addr.Country} {
		part = strings.TrimSpace(part)
		if part == "" || (len(parts) > 0 && parts[len(parts)-1] == part) {
			continue
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

func (n *nominatim) get(ctx context.Context, path string, out any) error {
	if err := n.wait(ctx); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.base+path, nil)
	if err != nil {
		return fmt.Errorf("geocoder: build request: %w", err)
	}
	req.Header.Set("User-Agent", n.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("geocoder: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("geocoder: %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("geocoder: decode: %w", err)
	}
	return nil
}

func (n *nominatim) wait(ctx context.Context) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	if !n.last.IsZero() {
		if pause := nominatimMinInterval - time.Since(n.last); pause > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
	}
	n.last = time.Now()
	return nil
}
