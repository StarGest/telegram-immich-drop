package namematch

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

type Hit struct {
	Index int
	Score int
}

const (
	enKeys = "qwertyuiop[]asdfghjkl;'zxcvbnm,."
	ruKeys = "йцукенгшщзхъфывапролджэячсмитьбю"
)

var (
	enToRu = layoutMap(enKeys, ruKeys)
	ruToEn = layoutMap(ruKeys, enKeys)
)

func layoutMap(from, to string) map[rune]rune {
	f, t := []rune(from), []rune(to)
	m := make(map[rune]rune, len(f))
	for i, r := range f {
		m[r] = t[i]
	}
	return m
}

func Normalize(s string) string {
	var b strings.Builder
	gap := true
	for _, r := range strings.ToLower(s) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			gap = false
			continue
		}
		if !gap {
			b.WriteByte(' ')
			gap = true
		}
	}
	return strings.TrimSpace(b.String())
}

func swapLayout(s string, m map[rune]rune) string {
	out := []rune(strings.ToLower(s))
	changed := false
	for i, r := range out {
		if to, ok := m[r]; ok {
			out[i] = to
			changed = true
		}
	}
	if !changed {
		return ""
	}
	return string(out)
}

// the query may be typed in the wrong keyboard layout, so it has up to three readings
func variants(query string) [][]string {
	raw := []string{query, swapLayout(query, enToRu), swapLayout(query, ruToEn)}
	var out [][]string
	seen := map[string]bool{}
	for _, v := range raw {
		n := Normalize(v)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, strings.Fields(n))
	}
	return out
}

func allowed(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 6:
		return 1
	}
	return 2
}

func distance(a, b []rune) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

func tokenScore(q, n string) int {
	switch {
	case q == n:
		return 100
	case strings.HasPrefix(n, q):
		return 80
	case len([]rune(q)) >= 2 && strings.Contains(n, q):
		return 50
	}

	qr, nr := []rune(q), []rune(n)
	limit := allowed(len(qr))
	if limit == 0 {
		return 0
	}
	if d := distance(qr, nr); d <= limit {
		return 40 - 10*d
	}
	if len(nr) > len(qr) {
		if d := distance(qr, nr[:len(qr)]); d <= limit {
			return 30 - 10*d
		}
	}
	return 0
}

func nameScore(query []string, name []string) int {
	total := 0
	for _, q := range query {
		best := 0
		for _, n := range name {
			best = max(best, tokenScore(q, n))
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	// shorter names win on equal matches
	return total*10 - max(0, len(name)-len(query))
}

// names keep the caller order on equal score, so sort them by relevance first
func Search(query string, names []string) []Hit {
	vs := variants(query)
	if len(vs) == 0 {
		return nil
	}

	var hits []Hit
	for i, name := range names {
		tokens := strings.Fields(Normalize(name))
		best := 0
		for _, v := range vs {
			best = max(best, nameScore(v, tokens))
		}
		if best > 0 {
			hits = append(hits, Hit{Index: i, Score: best})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].Score > hits[b].Score })
	return hits
}

func sortedKey(s string) string {
	f := strings.Fields(Normalize(s))
	slices.Sort(f)
	return strings.Join(f, " ")
}

func Similar(a, b string) bool {
	ka, kb := sortedKey(a), sortedKey(b)
	if ka == "" || kb == "" {
		return false
	}
	if ka == kb {
		return true
	}
	ra, rb := []rune(ka), []rune(kb)
	return min(len(ra), len(rb)) >= 5 && distance(ra, rb) <= 1
}
