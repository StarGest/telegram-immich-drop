package faces

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestCropRectInsideImage(t *testing.T) {
	cases := []struct {
		name   string
		box    Box
		pw, ph int
	}{
		{"center", Box{400, 300, 500, 420}, 1000, 800},
		{"top edge", Box{450, 0, 550, 90}, 1000, 800},
		{"bottom right", Box{900, 700, 1000, 800}, 1000, 800},
		{"huge face", Box{0, 0, 1000, 800}, 1000, 800},
		{"tiny face", Box{10, 10, 14, 15}, 1000, 800},
		{"profile", Box{300, 200, 340, 300}, 1000, 800},
	}
	for _, tc := range cases {
		r := CropRect(tc.box, tc.pw, tc.ph)
		if r.Min.X < 0 || r.Min.Y < 0 || r.Max.X > tc.pw || r.Max.Y > tc.ph {
			t.Errorf("%s: %v leaves the image", tc.name, r)
		}
		if r.Dx() != r.Dy() {
			t.Errorf("%s: %v is not square", tc.name, r)
		}
		if r.Dx() < 1 {
			t.Errorf("%s: empty crop", tc.name)
		}
	}
}

func TestCropRectKeepsFace(t *testing.T) {
	box := Box{400, 300, 500, 420}
	r := CropRect(box, 1000, 800)
	face := image.Rect(400, 300, 500, 420)
	if !face.In(r) {
		t.Errorf("crop %v cuts the face %v", r, face)
	}
	if r.Dx() < 190 {
		t.Errorf("crop %v has no room for hair and chin", r)
	}
}

func TestScaleBoxPlain(t *testing.T) {
	s := Source{Box: Box{100, 200, 300, 400}, ImgW: 4000, ImgH: 3000}
	got := ScaleBox(s, 1440, 1080)
	want := Box{36, 72, 108, 144}
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestScaleBoxSamePreview(t *testing.T) {
	s := Source{Box: Box{499, 1198, 750, 1556}, ImgW: 1440, ImgH: 3127}
	if got := ScaleBox(s, 1440, 3127); got != s.Box {
		t.Errorf("same size must keep the box, got %v", got)
	}
	if got := ScaleBox(Source{Box: s.Box}, 1440, 3127); got != s.Box {
		t.Errorf("unknown size must keep the box, got %v", got)
	}
}

func solid(c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestGridRects(t *testing.T) {
	const width = cmpWidth - 2*gap
	for n := 1; n <= MaxTiles; n++ {
		rects, w, h := gridRects(n, width, cmpCell)
		if len(rects) != n {
			t.Fatalf("n=%d: %d rects", n, len(rects))
		}
		bounds := image.Rect(0, 0, w, h)
		for i, r := range rects {
			if !r.In(bounds) || r.Dx() != r.Dy() {
				t.Errorf("n=%d: rect %d %v outside %v or not square", n, i, r, bounds)
			}
			for j := i + 1; j < len(rects); j++ {
				// a gap keeps the faces from merging into one blob
				if r.Inset(-gap + 1).Overlaps(rects[j]) {
					t.Errorf("n=%d: rects %d and %d are closer than the gap", n, i, j)
				}
			}
		}
		if w > width {
			t.Errorf("n=%d: width %d over %d", n, w, width)
		}
	}
	if rects, _, _ := gridRects(0, width, cmpCell); rects != nil {
		t.Error("zero tiles must give nothing")
	}
}

func whites(n int) []image.Image {
	out := make([]image.Image, n)
	for i := range out {
		out[i] = solid(color.White)
	}
	return out
}

func TestCompare(t *testing.T) {
	labels := CompareLabels{
		Merge:   "ВОЛЬЮТСЯ ВСЕ 9 ФОТО (тут 9)",
		Stays:   "ОСТАНЕТСЯ",
		Name:    "Николай",
		Count:   "1 → 10 фото",
		Note:    "9 фото станут фото Николай",
		Warning: "НЕОБРАТИМО",
	}
	want := 3*mergeCell + 2*mergeGap + 2*mergeBorder + mergePanel
	for _, n := range []int{1, 4, 9} {
		img := Compare(whites(1), whites(n), labels)
		if img == nil {
			t.Fatalf("n=%d: nil compare image", n)
		}
		b := img.Bounds()
		if b.Dx() != want || b.Dy() < mergeHead+cmpCell+mergeFoot {
			t.Errorf("n=%d: size %v", n, b)
		}
		rgba := img.(*image.RGBA)
		// the grid area is orange, the target panel green, the warning red
		if c := rgba.RGBAAt(2, 2); c != mergeBand {
			t.Errorf("n=%d: grid area is %v", n, c)
		}
		if c := rgba.RGBAAt(b.Dx()-2, 2); c != keepBand {
			t.Errorf("n=%d: target panel is %v", n, c)
		}
		if c := rgba.RGBAAt(b.Dx()/2, b.Dy()-2); c != warnBand {
			t.Errorf("n=%d: warning strip is %v", n, c)
		}
	}
	// a short cluster used to cut the target panel, the name went under the red strip
	labels.Name = "Елизавета Александровна Кузнецова"
	for _, n := range []int{1, 2, 3} {
		img := Compare(whites(3), whites(n), labels).(*image.RGBA)
		if h := img.Bounds().Dy(); h < 700 {
			t.Errorf("n=%d: height %d is too short for the target panel", n, h)
		}
	}

	if Compare(nil, whites(3), labels) != nil {
		t.Error("no target tiles must give nil")
	}
	if Compare(whites(1), nil, labels) != nil {
		t.Error("no source tiles must give nil")
	}
}

func TestGridMarks(t *testing.T) {
	img := Grid(whites(4), 2, []int{0, 1, 0, 3}).(*image.RGBA)
	cell := (cmpWidth - gap) / 2
	// the starred cells get a yellow frame, numbered ones do not
	if c := img.RGBAAt(gap, gap+cell/2); c != starColor {
		t.Errorf("cover cell frame: %v", c)
	}
	if c := img.RGBAAt(2*gap+cell, gap+cell/2); c == starColor {
		t.Errorf("numbered cell must not be framed")
	}
	if c := img.RGBAAt(gap, 2*gap+cell+cell/2); c != starColor {
		t.Errorf("cover photo cell frame: %v", c)
	}
	if Grid(nil, 2, nil) != nil {
		t.Error("empty grid must give nil")
	}
}

func TestWrapText(t *testing.T) {
	lines, size := wrapText("Елизавета Александровна Кузнецова", 264, 30, 12)
	if size != 30 || len(lines) < 2 {
		t.Errorf("long name: %v at %.0f", lines, size)
	}
	for _, ln := range lines {
		if w := textWidth(ln, size); w > 264 {
			t.Errorf("line %q is %d px wide", ln, w)
		}
	}

	lines, size = wrapText("ЕлизаветаАлександровнаКузнецова", 264, 30, 12)
	if len(lines) != 1 || size >= 30 {
		t.Errorf("a word without spaces shrinks the font: %v at %.0f", lines, size)
	}
	if w := textWidth(lines[0], size); w > 264 {
		t.Errorf("word is %d px wide", w)
	}

	if lines, _ := wrapText("   ", 200, 26, 20); lines != nil {
		t.Errorf("blank text must give nothing: %v", lines)
	}
}

func TestSheet(t *testing.T) {
	for n := 1; n <= SheetTiles; n++ {
		tiles := whites(n)
		tiles[0] = nil
		img := Sheet(tiles, 7)
		if img == nil {
			t.Fatalf("n=%d: nil sheet", n)
		}
		if w := img.Bounds().Dx(); w > cmpWidth {
			t.Errorf("n=%d: width %d", n, w)
		}
	}
	if Sheet(nil, 1) != nil {
		t.Error("empty page must give nil")
	}
}

func TestFitText(t *testing.T) {
	face := newFace(26)
	defer func() { _ = face.Close() }()
	long := "Очень длинное имя человека, которое точно не влезет в плашку"
	got := fitText(face, long, 200)
	if got == long || !strings.HasSuffix(got, "…") {
		t.Errorf("long text must be cut, got %q", got)
	}
	if got := fitText(face, "Катя", 200); got != "Катя" {
		t.Errorf("short text must stay, got %q", got)
	}
}

func TestPickSpread(t *testing.T) {
	got := PickSpread(100, 9)
	if len(got) != 9 || got[0] < 0 || got[8] >= 100 {
		t.Fatalf("got %v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i] <= got[i-1] {
			t.Errorf("not increasing: %v", got)
		}
	}
	if got := PickSpread(3, 9); len(got) != 3 {
		t.Errorf("short list: %v", got)
	}
}
