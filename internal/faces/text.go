package faces

import (
	"image"
	"image/color"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// go fonts cover cyrillic, so labels can be drawn in any shipped locale
var boldFont = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		panic(err)
	}
	return f
})

// a face keeps glyph buffers, one per call keeps it safe for parallel renders
func newFace(size float64) font.Face {
	face, err := opentype.NewFace(boldFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return face
}

func fitText(face font.Face, text string, width int) string {
	limit := fixed.I(width)
	if font.MeasureString(face, text) <= limit {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		s := string(runes) + "…"
		if font.MeasureString(face, s) <= limit {
			return s
		}
	}
	return ""
}

// puts one line into r, vertically centered, cut with an ellipsis when too wide
func drawText(dst *image.RGBA, r image.Rectangle, text string, size float64, c color.Color, center bool) {
	face := newFace(size)
	defer func() { _ = face.Close() }()

	text = fitText(face, text, r.Dx())
	m := face.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	x := r.Min.X
	if center {
		x += (r.Dx() - font.MeasureString(face, text).Ceil()) / 2
	}
	y := r.Min.Y + (r.Dy()-h)/2 + m.Ascent.Ceil()

	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(text)
}

func textWidth(text string, size float64) int {
	face := newFace(size)
	defer func() { _ = face.Close() }()
	return font.MeasureString(face, text).Ceil()
}

func widestWord(text string, size float64) int {
	w := 0
	for _, word := range strings.Fields(text) {
		w = max(w, textWidth(word, size))
	}
	return w
}

// breaks text on spaces, a long word is cut at a dash, the font shrinks while the longest word still overflows
func wrapText(text string, width int, size, minSize float64) ([]string, float64) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, size
	}
	for size > minSize && widestWord(text, size) > width {
		size -= 2
	}

	var lines []string
	cur := ""
	for _, word := range strings.Fields(text) {
		cand := word
		if cur != "" {
			cand = cur + " " + word
		}
		if textWidth(cand, size) <= width {
			cur = cand
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		cur = word
		for textWidth(cur, size) > width {
			cut := -1
			for i := len(cur) - 1; i > 0; i-- {
				if cur[i] == '-' && textWidth(cur[:i+1], size) <= width {
					cut = i
					break
				}
			}
			if cut < 0 {
				break
			}
			lines = append(lines, cur[:cut+1])
			cur = cur[cut+1:]
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines, size
}

// writes lines from y down, cut with an ellipsis only when the last one does not fit the width, returns the bottom
func drawWrapped(dst *image.RGBA, x, y, width int, lines []string, size float64, c color.Color) int {
	for _, ln := range lines {
		drawText(dst, image.Rect(x, y, x+width, y+int(size)+6), ln, size, c, false)
		y += int(size) + 8
	}
	return y
}
