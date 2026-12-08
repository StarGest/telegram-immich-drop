package geo

import "math"

type Point struct {
	Lat, Lon float64
	At       int64
	Accuracy float64
}

func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// gps jitter on top of the reported accuracy, so points a second apart do not look like a jump
const jitterM = 200

func Reachable(a, b Point, maxKmh float64) bool {
	dt := math.Abs(float64(b.At - a.At))
	limit := jitterM + a.Accuracy + b.Accuracy + maxKmh/3.6*dt
	return Distance(a.Lat, a.Lon, b.Lat, b.Lon) <= limit
}

// Chains splits time-sorted points into tracks that can be driven at maxKmh and returns
// the chain index of every point plus the number of chains. A spoofed stretch forms its
// own chain, and the real track picks up again where it left off.
func Chains(points []Point, maxKmh float64) ([]int, int) {
	ids := make([]int, len(points))
	if maxKmh <= 0 {
		if len(points) == 0 {
			return ids, 0
		}
		return ids, 1
	}

	var last []Point
	for i, p := range points {
		best := -1
		for c, l := range last {
			if !Reachable(l, p, maxKmh) {
				continue
			}
			// the freshest reachable chain wins, an old one is reachable from almost anywhere
			if best < 0 || l.At > last[best].At {
				best = c
			}
		}
		if best < 0 {
			best = len(last)
			last = append(last, p)
		}
		last[best] = p
		ids[i] = best
	}
	return ids, len(last)
}
