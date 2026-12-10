package faces

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"

	"golang.org/x/image/draw"
)

type Box struct {
	X1, Y1, X2, Y2 float64
}

// the box as immich reports it, imgW and imgH are the size it refers to
type Source struct {
	Box        Box
	ImgW, ImgH int
}

func (b Box) w() float64 { return b.X2 - b.X1 }
func (b Box) h() float64 { return b.Y2 - b.Y1 }

// ScaleBox maps the immich box onto the decoded preview of pw x ph.
// the box is in preview pixels already, the scale only matters when the preview size setting changed after detection
func ScaleBox(s Source, pw, ph int) Box {
	if s.ImgW <= 0 || s.ImgH <= 0 || pw <= 0 || ph <= 0 {
		return s.Box
	}
	sx, sy := float64(pw)/float64(s.ImgW), float64(ph)/float64(s.ImgH)
	b := s.Box
	return Box{b.X1 * sx, b.Y1 * sy, b.X2 * sx, b.Y2 * sy}
}

// CropRect is a square window around the face. immich boxes are tight and often miss
// hair and chin, so the window is about twice the box and nudged up
func CropRect(b Box, pw, ph int) image.Rectangle {
	limit := float64(min(pw, ph))
	size := math.Max(b.w(), b.h()) * 1.9
	size = math.Min(math.Max(size, 16), limit)

	cx := (b.X1 + b.X2) / 2
	cy := (b.Y1+b.Y2)/2 - b.h()*0.08

	x0 := math.Min(math.Max(cx-size/2, 0), float64(pw)-size)
	y0 := math.Min(math.Max(cy-size/2, 0), float64(ph)-size)

	s := int(math.Round(size))
	x, y := int(math.Round(x0)), int(math.Round(y0))
	return image.Rect(x, y, min(x+s, pw), min(y+s, ph))
}

// Portrait cuts the face out of the decoded preview and scales it to side x side
func Portrait(src image.Image, s Source, side int) image.Image {
	bounds := src.Bounds()
	box := ScaleBox(s, bounds.Dx(), bounds.Dy())
	r := CropRect(box, bounds.Dx(), bounds.Dy()).Add(bounds.Min)

	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, r, draw.Src, nil)
	return dst
}

func EncodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("faces: encode: %w", err)
	}
	return buf.Bytes(), nil
}
