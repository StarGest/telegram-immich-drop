package geo

import "testing"

func TestDistance(t *testing.T) {
	// moscow to saint petersburg is about 634 km
	d := Distance(55.7558, 37.6173, 59.9343, 30.3351)
	if d < 625000 || d > 640000 {
		t.Errorf("distance = %.0f", d)
	}
}

func TestChains(t *testing.T) {
	onRoad := func(at int64, k float64) Point { return Point{Lat: 55.60 + k*0.001, Lon: 37.70, At: at, Accuracy: 10} }
	fake := func(at int64) Point { return Point{Lat: 55.80, Lon: 37.30, At: at, Accuracy: 5} }

	cases := []struct {
		name   string
		points []Point
		want   int
	}{
		{"empty", nil, 0},
		{"one track", []Point{onRoad(0, 0), onRoad(60, 1), onRoad(120, 2)}, 1},
		{"jitter a second apart", []Point{onRoad(0, 0), {Lat: 55.6012, Lon: 37.70, At: 1, Accuracy: 30}}, 1},
		{"spoofed stretch", []Point{onRoad(0, 0), onRoad(60, 1), fake(90), fake(93), fake(96), onRoad(150, 2), onRoad(210, 3)}, 2},
		{"long gap is fine", []Point{onRoad(0, 0), fake(4 * 3600)}, 1},
	}
	for _, c := range cases {
		if _, n := Chains(c.points, 250); n != c.want {
			t.Errorf("%s: chains = %d, want %d", c.name, n, c.want)
		}
	}

	ids, _ := Chains([]Point{onRoad(0, 0), fake(30), onRoad(60, 1)}, 250)
	if ids[0] != ids[2] || ids[1] == ids[0] {
		t.Errorf("real track must resume its chain: %v", ids)
	}

	if _, n := Chains([]Point{onRoad(0, 0), fake(30)}, 0); n != 1 {
		t.Errorf("zero speed must disable the check, got %d chains", n)
	}
}
