package telegram

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

func TestParseBirth(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"31.12.1985", "1985-12-31", true},
		{"1.2.1985", "1985-02-01", true},
		{"1985-12-31", "1985-12-31", true},
		{"31/12/1985", "1985-12-31", true},
		{"  01.01.1905 ", "1905-01-01", true},
		{"31.12.85", "1985-12-31", true},
		{"01.02.05", "2005-02-01", true},
		{"01.02.45", "1945-02-01", true},
		{"31.12.2027", "", false},
		{"11.12.2026", "", false},
		{"30.02.1990", "", false},
		{"01.01.1700", "", false},
		{"вчера", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := parseBirth(tc.in, now)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%q: got %q %v, want %q %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDaysIn(t *testing.T) {
	cases := []struct{ y, m, want int }{
		{2024, 2, 29},
		{2023, 2, 28},
		{1900, 2, 28},
		{2000, 2, 29},
		{2026, 12, 31},
		{2026, 4, 30},
	}
	for _, tc := range cases {
		if got := daysIn(tc.y, tc.m); got != tc.want {
			t.Errorf("%d-%d: got %d, want %d", tc.y, tc.m, got, tc.want)
		}
	}
}

func TestFaceCount(t *testing.T) {
	people := []immich.Person{
		{ID: "1", Name: "Ann"},
		{ID: "2", Name: "Bob", IsHidden: true},
		{ID: "3"},
		{ID: "4"},
		{ID: "5", IsHidden: true},
	}
	st := faceCount(people)
	if st.total != 5 || st.named != 1 || st.unnamed != 2 || st.hidden != 2 {
		t.Errorf("stats = %+v", st)
	}
	if got := len(faceUnnamed(people)); got != 2 {
		t.Errorf("unnamed = %d", got)
	}
	if got := len(faceNamed(people)); got != 1 {
		t.Errorf("named = %d", got)
	}
	if got := len(faceHidden(people)); got != 2 {
		t.Errorf("hidden = %d", got)
	}
}

func TestFaceFilter(t *testing.T) {
	people := []immich.Person{
		{ID: "1", Name: "Иван Петров"},
		{ID: "2", Name: "Мария Сидорова"},
		{ID: "3", Name: "Ёлка"},
	}
	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"1", "2", "3"}},
		{"ИВАН", []string{"1"}},
		{"сидорва", []string{"2"}},
		{"елка", []string{"3"}},
		{"vfhbz", []string{"2"}},
		{"ничего", nil},
	}
	for _, tc := range cases {
		var got []string
		for _, p := range faceFilter(people, tc.query) {
			got = append(got, p.ID)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%q: got %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestDropByIDKeepsAliasedLists(t *testing.T) {
	all := []immich.Person{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	s := &faceSession{all: all, list: all}
	s.dropPerson("b", true)
	if len(s.all) != 2 || len(s.list) != 2 || s.all[1].ID != "c" || s.list[1].ID != "c" {
		t.Errorf("all = %v list = %v", s.all, s.list)
	}
}

func TestFaceSlice(t *testing.T) {
	list := make([]immich.Person, 14)
	items, from, pages := faceSlice(list, 2)
	if pages != 3 || from != 12 || len(items) != 2 {
		t.Errorf("page 2: from %d pages %d items %d", from, pages, len(items))
	}
	items, from, _ = faceSlice(list, 99)
	if from != 12 || len(items) != 2 {
		t.Errorf("clamp: from %d items %d", from, len(items))
	}
	items, from, pages = faceSlice(nil, 0)
	if pages != 1 || from != 0 || len(items) != 0 {
		t.Errorf("empty: from %d pages %d items %d", from, pages, len(items))
	}
}

func TestFaceCardKeyboard(t *testing.T) {
	name := "Anna"
	cases := map[string]*faceSession{
		"unnamed queue": {l: i18n.Get("ru"), kind: kindQueue, card: &faceCard{
			p: immich.Person{ID: "p"}, total: 12, assets: make([]immich.PersonAsset, 3),
		}},
		"big named queue": {l: i18n.Get("en"), kind: kindQueue, card: &faceCard{
			p: immich.Person{ID: "p", Name: name}, total: 70, assets: make([]immich.PersonAsset, 3),
		}},
		"hidden in catalog": {l: i18n.Get("ru"), kind: kindHidden, page: 3, card: &faceCard{
			p: immich.Person{ID: "p", IsHidden: true}, total: 5, assets: make([]immich.PersonAsset, 1),
		}},
		"no photos": {l: i18n.Get("ru"), kind: kindNamed, card: &faceCard{p: immich.Person{ID: "p", Name: name}}},
	}

	for title, s := range cases {
		kb := faceCardKeyboard(s)
		var data []string
		for _, row := range kb.InlineKeyboard {
			for _, b := range row {
				if b.Text == "" || strings.HasPrefix(b.Text, "face.") {
					t.Errorf("%s: bad button text %q", title, b.Text)
				}
				if len(b.CallbackData) == 0 || len(b.CallbackData) > 64 {
					t.Errorf("%s: callback %q", title, b.CallbackData)
				}
				data = append(data, b.CallbackData)
			}
		}
		joined := strings.Join(data, " ")
		switch title {
		case "unnamed queue":
			if !strings.Contains(joined, "f:sk") || strings.Contains(joined, "f:uh") {
				t.Errorf("%s: %s", title, joined)
			}
		case "hidden in catalog":
			if !strings.Contains(joined, "f:uh") || strings.Contains(joined, "f:sk") || !strings.Contains(joined, "f:l:3") {
				t.Errorf("%s: %s", title, joined)
			}
		case "no photos":
			if strings.Contains(joined, "f:pv") || strings.Contains(joined, "f:cv") {
				t.Errorf("%s: %s", title, joined)
			}
		}
	}
}

func TestFaceGridKeyboard(t *testing.T) {
	card := &faceCard{
		p: immich.Person{ID: "p", Name: "Катя"}, total: 20, view: faceView6, page: 1, cover: "a7",
		assets: make([]immich.PersonAsset, 20),
	}
	for i := range card.assets {
		card.assets[i] = immich.PersonAsset{ID: fmt.Sprintf("a%d", i)}
	}
	s := &faceSession{l: i18n.Get("ru"), kind: kindNamed, card: card, gen: 3}

	var texts, data []string
	for _, row := range faceGridKeyboard(s).InlineKeyboard {
		for _, b := range row {
			texts = append(texts, b.Text)
			data = append(data, b.CallbackData)
		}
	}
	joined := strings.Join(data, " ")
	for _, want := range []string{"f:v1", "f:vp", "f:vn", "f:cvi.3:6", "f:cvi.3:11"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	// the current cover has no star button, the single photo action stays out of the grid
	if strings.Contains(joined, "f:cvi.3:7") {
		t.Errorf("cover must not offer itself: %s", joined)
	}
	if strings.Contains(joined, "f:cv.3") {
		t.Errorf("grid must not use the single photo cover action: %s", joined)
	}
	if !strings.Contains(strings.Join(texts, " "), "⭐ 1") {
		t.Errorf("star buttons: %v", texts)
	}

	text := (&Bot{}).faceCardText(s, true)
	for _, want := range []string{"7–12 из 20", "⭐"} {
		if !strings.Contains(text, want) {
			t.Errorf("grid text lacks %q:\n%s", want, text)
		}
	}
}

func TestFaceWithClose(t *testing.T) {
	l := i18n.Get("ru")
	got := faceWithClose(l, kb(btn("a", "f:z")))
	last := got.InlineKeyboard[len(got.InlineKeyboard)-1]
	if len(got.InlineKeyboard) != 2 || last[0].CallbackData != "f:c" {
		t.Errorf("close must be added at the bottom: %v", got.InlineKeyboard)
	}
	if again := faceWithClose(l, got); len(again.InlineKeyboard) != 2 {
		t.Errorf("close must not be added twice: %v", again.InlineKeyboard)
	}
	if empty := faceWithClose(l, nil); len(empty.InlineKeyboard) != 1 {
		t.Errorf("a screen without buttons still gets close: %v", empty.InlineKeyboard)
	}
}

func TestFaceRandomOrder(t *testing.T) {
	list := []immich.Person{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}}
	seen := map[string]int64{"a": 30, "b": 10}
	for range 20 {
		got := faceRandomOrder(list, seen)
		if len(got) != 5 || got[3].ID != "b" || got[4].ID != "a" {
			t.Fatalf("unseen first, then the oldest seen: %v", got)
		}
	}
	if list[0].ID != "a" {
		t.Error("the source list must stay untouched")
	}
}

func TestFaceGridStarsFollowColumns(t *testing.T) {
	card := &faceCard{p: immich.Person{ID: "p"}, total: 8, view: faceView4, assets: make([]immich.PersonAsset, 8)}
	for i := range card.assets {
		card.assets[i] = immich.PersonAsset{ID: fmt.Sprintf("a%d", i)}
	}
	s := &faceSession{l: i18n.Get("ru"), kind: kindQueue, card: card}
	rows := faceGridKeyboard(s).InlineKeyboard
	var starRows []int
	for _, row := range rows {
		if strings.HasPrefix(row[0].Text, "⭐") {
			starRows = append(starRows, len(row))
		}
	}
	if fmt.Sprint(starRows) != "[2 2]" {
		t.Errorf("4 view stars per row: %v", starRows)
	}
	// navigation first, skip alone right under it, back next to close at the very bottom
	if rows[0][0].CallbackData != "f:vp" || len(rows[1]) != 1 || !strings.HasPrefix(rows[1][0].CallbackData, "f:sk") {
		t.Errorf("row order: %v / %v", rows[0], rows[1])
	}
	last := rows[len(rows)-1]
	if len(last) != 2 || last[0].CallbackData != "f:m" || last[1].CallbackData != "f:c" {
		t.Errorf("last row: %v", last)
	}
	if got := faceWithClose(s.l, faceGridKeyboard(s)); len(got.InlineKeyboard) != len(rows) {
		t.Error("close must not be added twice")
	}
}

func TestFaceGridPages(t *testing.T) {
	card := &faceCard{view: faceView4, assets: make([]immich.PersonAsset, 10)}
	if card.gridPages() != 3 || card.gridOffset(1) != 4 || card.gridCount(0) != 4 {
		t.Errorf("plain grid: pages %d offset %d count %d", card.gridPages(), card.gridOffset(1), card.gridCount(0))
	}

	card.coverImg = solidTile()
	if card.gridPages() != 3 || card.gridOffset(1) != 3 || card.gridOffset(2) != 7 || card.gridCount(0) != 3 {
		t.Errorf("cover grid: pages %d offset1 %d offset2 %d count %d", card.gridPages(), card.gridOffset(1), card.gridOffset(2), card.gridCount(0))
	}
	if card.pageOfView(2, faceView4) != 0 || card.pageOfView(3, faceView4) != 1 || card.pageOfView(7, faceView4) != 2 {
		t.Error("pageOfView must keep the first photo of a page")
	}
	if card.pageOfView(4, faceView6) != 0 || card.pageOfView(5, faceView6) != 1 || card.pageOfView(11, faceView6) != 2 {
		t.Error("view 6 with a cover keeps five photos on the first page")
	}
}

func solidTile() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	return img
}

func TestFaceCardMergeWarning(t *testing.T) {
	mk := func(total int) string {
		s := &faceSession{l: i18n.Get("ru"), kind: kindQueue, card: &faceCard{p: immich.Person{ID: "p"}, total: total}}
		for _, row := range faceCardKeyboard(s).InlineKeyboard {
			for _, b := range row {
				if b.CallbackData == "f:mg" {
					return b.Text
				}
			}
		}
		return ""
	}
	if got := mk(30); !strings.HasPrefix(got, "🔗") {
		t.Errorf("30 photos: %q", got)
	}
	if got := mk(31); !strings.HasPrefix(got, "⚠️") {
		t.Errorf("31 photos: %q", got)
	}
}

func TestFaceCardText(t *testing.T) {
	bt := "1990-05-01"
	s := &faceSession{
		l: i18n.Get("ru"), kind: kindQueue, pos: 1, list: make([]immich.Person, 5),
		card: &faceCard{
			p:      immich.Person{ID: "p", Name: "A<b>", BirthDate: &bt},
			total:  9,
			idx:    0,
			assets: []immich.PersonAsset{{ID: "a", LocalDateTime: "2023-05-01T12:00:00.000Z"}},
		},
	}
	got := (&Bot{}).faceCardText(s, true)
	for _, want := range []string{"A&lt;b&gt;", "2 из 5", "1 из 9", "01.05.2023", "01.05.1990"} {
		if !strings.Contains(got, want) {
			t.Errorf("text lacks %q:\n%s", want, got)
		}
	}
	s.notice = "NOTE"
	if text := (&Bot{}).faceCardText(s, false); !strings.HasPrefix(text, "NOTE") || s.notice != "" {
		t.Errorf("notice must show once at the top: %q", text)
	}
}

func TestFaceLocaleKeysExist(t *testing.T) {
	files, err := filepath.Glob("face*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob: %v %v", files, err)
	}
	key := regexp.MustCompile(`"((?:face|bot\.cmd_face)[a-z_.]*)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range key.FindAllStringSubmatch(string(src), -1) {
			if strings.HasSuffix(m[1], ".jpg") {
				continue
			}
			for _, code := range []string{"ru", "en"} {
				l := i18n.Get(code)
				if l.T(m[1]) == m[1] {
					t.Errorf("%s: key %q missing in %s", f, m[1], code)
				}
			}
		}
	}
}

func TestFaceNamedCardHasNoTypeHint(t *testing.T) {
	s := &faceSession{l: i18n.Get("ru"), kind: kindNamed, list: make([]immich.Person, 1), card: &faceCard{
		p: immich.Person{ID: "p", Name: "Катя"}, total: 3, assets: make([]immich.PersonAsset, 3),
	}}
	text := (&Bot{}).faceCardText(s, true)
	if strings.Contains(text, i18n.Get("ru").T("face.hint_unnamed")) || strings.Contains(text, "💡") {
		t.Errorf("named card must not ask to type a name:\n%s", text)
	}
	s.card.p.Name = ""
	if text := (&Bot{}).faceCardText(s, true); !strings.Contains(text, "💡") {
		t.Errorf("unnamed card must keep the hint:\n%s", text)
	}
}

func TestFaceTakesName(t *testing.T) {
	named := &faceCard{p: immich.Person{ID: "p", Name: "Катя"}}
	unnamed := &faceCard{p: immich.Person{ID: "p"}}
	cases := []struct {
		mode faceMode
		card *faceCard
		want bool
	}{
		{faceModeCard, unnamed, true},
		{faceModeCard, named, false},
		{faceModeName, named, true},
		{faceModeName, unnamed, true},
		{faceModeCheck, unnamed, false},
		{faceModeCard, nil, false},
	}
	for i, tc := range cases {
		s := &faceSession{mode: tc.mode, card: tc.card}
		if got := s.takesName(); got != tc.want {
			t.Errorf("case %d: takesName = %v, want %v", i, got, tc.want)
		}
	}
	if !(&faceSession{mode: faceModeList}).readsText() || (&faceSession{mode: faceModeMenu}).readsText() {
		t.Error("list reads search text, menu does not")
	}
}

func TestFaceCoverFrame(t *testing.T) {
	s := &faceSession{l: i18n.Get("ru"), kind: kindNamed, list: make([]immich.Person, 1), card: &faceCard{
		p: immich.Person{ID: "p", Name: "Катя"}, total: 2, idx: -1, coverJPEG: []byte{1},
		assets: []immich.PersonAsset{{ID: "a1"}, {ID: "a2"}},
	}}
	var data []string
	for _, row := range faceCardKeyboard(s).InlineKeyboard {
		for _, b := range row {
			data = append(data, b.Text+"="+b.CallbackData)
		}
	}
	joined := strings.Join(data, " ")
	if !strings.Contains(joined, "Это текущая обложка=f:z") || strings.Contains(joined, "f:cv") {
		t.Errorf("cover frame buttons: %s", joined)
	}
	if text := (&Bot{}).faceCardText(s, true); !strings.Contains(text, "Текущая обложка") {
		t.Errorf("cover frame text:\n%s", text)
	}

	s.card.idx, s.card.cover = 1, "a2"
	joined = ""
	for _, row := range faceCardKeyboard(s).InlineKeyboard {
		for _, b := range row {
			joined += b.Text + "=" + b.CallbackData + " "
		}
	}
	if !strings.Contains(joined, "На обложке=f:z") {
		t.Errorf("chosen cover must be marked: %s", joined)
	}
}

func TestSheetLabel(t *testing.T) {
	l := i18n.Get("ru")
	counts := map[string]int{"a": 602, "b": 7435}
	if got := sheetLabel(l, 1, immich.Person{ID: "a"}, counts); got != "1 · 602 фото" {
		t.Errorf("unnamed: %q", got)
	}
	if got := sheetLabel(l, 4, immich.Person{ID: "b", Name: "Катя"}, counts); got != "4 · Катя · 7435 фото" {
		t.Errorf("named: %q", got)
	}
	if got := sheetLabel(i18n.Get("en"), 2, immich.Person{ID: "c"}, map[string]int{"c": 1}); got != "2 · 1 photo" {
		t.Errorf("en: %q", got)
	}
	if got := sheetLabel(l, 3, immich.Person{ID: "x"}, counts); got != "3" {
		t.Errorf("no count: %q", got)
	}
}
