package geocoder

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const (
	ProviderImmich    = "immich"
	ProviderNominatim = "nominatim"
)

type Place struct {
	Name      string
	Admin1    string
	Admin2    string
	Latitude  float64
	Longitude float64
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

func Unique(places []Place) []Place {
	out := make([]Place, 0, len(places))
	seen := make(map[string]bool, len(places))
	for _, p := range places {
		key := strings.ToLower(strings.Join(strings.Fields(p.DisplayName()), " "))
		if key == "" {
			key = fmt.Sprintf("%.5f,%.5f", p.Latitude, p.Longitude)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// lang is the reader's language: immich ignores it, nominatim sends it as accept-language
type Geocoder interface {
	Search(ctx context.Context, apiKey, lang, query string) ([]Place, error)
	Reverse(ctx context.Context, apiKey, lang string, lat, lon float64) (string, error)
}

type Options struct {
	Provider  string
	BaseURL   string
	UserAgent string
	Logger    *slog.Logger
}

func New(opts Options, client *immich.Client) (Geocoder, error) {
	switch strings.ToLower(strings.TrimSpace(opts.Provider)) {
	case "", ProviderImmich:
		return &immichGeocoder{client: client}, nil

	case ProviderNominatim:
		if strings.TrimSpace(opts.UserAgent) == "" {
			return nil, fmt.Errorf("geocoder: nominatim requires NOMINATIM_USER_AGENT with owner contact")
		}
		return newNominatim(opts.BaseURL, opts.UserAgent, opts.Logger), nil

	default:
		return nil, fmt.Errorf("geocoder: unknown provider %q (want %q or %q)",
			opts.Provider, ProviderImmich, ProviderNominatim)
	}
}

type immichGeocoder struct {
	client *immich.Client
}

func (g *immichGeocoder) Search(ctx context.Context, apiKey, _, query string) ([]Place, error) {
	places, err := g.client.WithKey(apiKey).SearchPlaces(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]Place, 0, len(places))
	for _, p := range places {
		out = append(out, Place{
			Name: p.Name, Admin1: p.Admin1, Admin2: p.Admin2,
			Latitude: p.Latitude, Longitude: p.Longitude,
		})
	}
	return Unique(out), nil
}

func (g *immichGeocoder) Reverse(ctx context.Context, apiKey, _ string, lat, lon float64) (string, error) {
	return g.client.WithKey(apiKey).ReverseGeocode(ctx, lat, lon)
}
