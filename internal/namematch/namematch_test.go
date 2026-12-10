package namematch

import "testing"

func TestSearch(t *testing.T) {
	names := []string{"Иван Петров", "Ёлка Иванова", "Мария Сидорова", "John Smith"}
	cases := []struct {
		query string
		want  []int
	}{
		{"иван", []int{0, 1}},
		{"ИВАН ПЕТРОВ", []int{0}},
		{"петров иван", []int{0}},
		{"пертов", []int{0}},
		{"елка", []int{1}},
		{"ёлка", []int{1}},
		{"bdfy", []int{0, 1}},
		{"мар", []int{2}},
		{"смит", nil},
		{"jhon", []int{3}},
		{"", nil},
		{"zzz", nil},
	}
	for _, tc := range cases {
		var got []int
		for _, h := range Search(tc.query, names) {
			got = append(got, h.Index)
		}
		if len(got) != len(tc.want) {
			t.Errorf("%q: got %v, want %v", tc.query, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: got %v, want %v", tc.query, got, tc.want)
				break
			}
		}
	}
}

func TestSearchRanksExactFirst(t *testing.T) {
	hits := Search("анна", []string{"Ананас Анна-Мария", "Анна"})
	if len(hits) < 2 || hits[0].Index != 1 {
		t.Fatalf("exact match must go first, got %v", hits)
	}
}

func TestSimilar(t *testing.T) {
	yes := [][2]string{
		{"Иван Петров", "иван  петров"},
		{"Иван Петров", "Петров Иван"},
		{"Ёлка", "елка"},
		{"Мария Сидорова", "Мария Сидорва"},
	}
	for _, p := range yes {
		if !Similar(p[0], p[1]) {
			t.Errorf("%q and %q must be similar", p[0], p[1])
		}
	}
	no := [][2]string{
		{"Иван", "Иван Петров"},
		{"Анна", "Аня"},
		{"", "Иван"},
	}
	for _, p := range no {
		if Similar(p[0], p[1]) {
			t.Errorf("%q and %q must differ", p[0], p[1])
		}
	}
}

func TestDistance(t *testing.T) {
	if d := distance([]rune("ab"), []rune("ba")); d != 1 {
		t.Errorf("swap: got %d", d)
	}
	if d := distance([]rune("kitten"), []rune("sitting")); d != 3 {
		t.Errorf("kitten: got %d", d)
	}
}
