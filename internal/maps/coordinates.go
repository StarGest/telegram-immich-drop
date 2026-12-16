package maps

import (
	"math"
	"strings"
)

func decodeGe0(code string) Point {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	if len(code) == 10 && strings.IndexByte(alphabet, code[0]) >= 0 {
		code = code[1:]
	}
	if len(code) != 9 || code == "wAAAAAAAA" {
		return Point{}
	}
	var lat, lon int
	for i := range len(code) {
		v := strings.IndexByte(alphabet, code[i])
		if v < 0 {
			return Point{}
		}
		for shift := 4; shift >= 0; shift -= 2 {
			lat = lat<<1 | ((v >> (shift + 1)) & 1)
			lon = lon<<1 | ((v >> shift) & 1)
		}
	}
	// ge0 uses the midpoint of the three missing low bits
	return Point{float64(lat*8+4)/(1<<30-1)*180 - 90, float64(lon*8+4)/(1<<30)*360 - 180}
}
func (p Point) wgs84() Point {
	if p.Lon < 72.004 || p.Lon > 137.8347 || p.Lat < 0.8293 || p.Lat > 55.8271 {
		return p
	}
	result := p
	for range 3 {
		x, y := result.Lon-105, result.Lat-35
		const rad = math.Pi / 180
		const a = 6378245.0
		const e = 0.00669342162296594323
		wave := func(t float64) float64 { return math.Sin(t * math.Pi) }
		base := 40.0 / 3 * (wave(6*x) + wave(2*x))
		dy := -100 + 2*x + 3*y + .2*y*y + .1*x*y + .2*math.Sqrt(math.Abs(x)) + base + 2.0/3*(20*wave(y)+40*wave(y/3)+160*wave(y/12)+320*wave(y/30))
		dx := 300 + x + 2*y + .1*x*x + .1*x*y + .1*math.Sqrt(math.Abs(x)) + base + 2.0/3*(20*wave(x)+40*wave(x/3)+150*wave(x/12)+300*wave(x/30))
		sin, cos := math.Sincos(result.Lat * rad)
		m := 1 - e*sin*sin
		result = Point{p.Lat - dy*m*math.Sqrt(m)/(a*(1-e)*rad), p.Lon - dx*math.Sqrt(m)/(a*cos*rad)}
	}
	return result
}
