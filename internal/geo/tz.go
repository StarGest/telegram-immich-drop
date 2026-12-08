package geo

import (
	"fmt"
	"time"

	"github.com/ringsaturn/tzf"
)

type Resolver struct {
	finder   tzf.F
	fallback *time.Location
}

func NewResolver(fallback *time.Location) (*Resolver, error) {
	finder, err := tzf.NewDefaultFinder()
	if err != nil {
		return nil, fmt.Errorf("geo: init tzf: %w", err)
	}
	if fallback == nil {
		fallback = time.UTC
	}
	return &Resolver{finder: finder, fallback: fallback}, nil
}

func (r *Resolver) Resolve(lat, lon float64, at time.Time) (tzName string, offsetSec int) {
	name := r.finder.GetTimezoneName(lon, lat)

	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc = r.fallback
		name = r.fallback.String()
	}

	_, offset := at.In(loc).Zone()
	return name, offset
}
