package media

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"

	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxSrcBytes  = 25 << 20
	maxSrcPixels = 12_000_000
)

type imageSpec struct {
	side    int
	quality int
	// tg takes photo_url up to 5MB, keep some room
	maxBytes int64
}

var (
	thumbSpec   = imageSpec{side: 320, quality: 80, maxBytes: 4 << 20}
	previewSpec = imageSpec{side: 1440, quality: 85, maxBytes: 4_800_000}
)

var errTooBig = errors.New("media: image too big")

// returns a temp file with a jpeg, caller closes and removes it
func toJPEG(src io.Reader, spec imageSpec) (*os.File, error) {
	in, err := os.CreateTemp("", "media-src-*")
	if err != nil {
		return nil, fmt.Errorf("media: tmp: %w", err)
	}
	defer func() {
		_ = in.Close()
		_ = os.Remove(in.Name())
	}()

	n, err := io.Copy(in, io.LimitReader(src, maxSrcBytes+1))
	if err != nil {
		return nil, fmt.Errorf("media: read src: %w", err)
	}
	if n > maxSrcBytes {
		return nil, errTooBig
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("media: seek: %w", err)
	}

	cfg, format, err := image.DecodeConfig(bufio.NewReader(in))
	if err != nil {
		return nil, fmt.Errorf("media: decode config: %w", err)
	}
	if cfg.Width*cfg.Height > maxSrcPixels {
		return nil, errTooBig
	}

	// immich preview is a jpeg already, no reason to touch it
	if format == "jpeg" && n <= spec.maxBytes && max(cfg.Width, cfg.Height) <= spec.side {
		return copyToTmp(in)
	}

	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("media: seek: %w", err)
	}
	img, _, err := image.Decode(bufio.NewReader(in))
	if err != nil {
		return nil, fmt.Errorf("media: decode: %w", err)
	}
	return encodeFit(img, spec)
}

func copyToTmp(in *os.File) (*os.File, error) {
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("media: seek: %w", err)
	}
	out, err := os.CreateTemp("", "media-out-*.jpg")
	if err != nil {
		return nil, fmt.Errorf("media: tmp: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		discard(out)
		return nil, fmt.Errorf("media: copy: %w", err)
	}
	return rewind(out)
}

func encodeFit(img image.Image, spec imageSpec) (*os.File, error) {
	side := spec.side
	scaled := fit(img, side)
	for _, q := range []int{spec.quality, 70, 55} {
		f, err := encodeJPEG(scaled, q, spec.maxBytes)
		if !errors.Is(err, errTooBig) {
			return f, err
		}
	}
	// still over the limit, shrink until it fits
	for side = side * 3 / 4; side >= 400; side = side * 3 / 4 {
		f, err := encodeJPEG(fit(img, side), 70, spec.maxBytes)
		if !errors.Is(err, errTooBig) {
			return f, err
		}
	}
	return nil, errTooBig
}

func encodeJPEG(img image.Image, quality int, limit int64) (*os.File, error) {
	out, err := os.CreateTemp("", "media-out-*.jpg")
	if err != nil {
		return nil, fmt.Errorf("media: tmp: %w", err)
	}
	if err := jpeg.Encode(out, img, &jpeg.Options{Quality: quality}); err != nil {
		discard(out)
		return nil, fmt.Errorf("media: encode: %w", err)
	}
	if st, err := out.Stat(); err != nil || st.Size() > limit {
		discard(out)
		if err != nil {
			return nil, fmt.Errorf("media: stat: %w", err)
		}
		return nil, errTooBig
	}
	return rewind(out)
}

func fit(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if max(w, h) <= side {
		return img
	}
	if w >= h {
		h = max(1, h*side/w)
		w = side
	} else {
		w = max(1, w*side/h)
		h = side
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

func rewind(f *os.File) (*os.File, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		discard(f)
		return nil, fmt.Errorf("media: seek: %w", err)
	}
	return f, nil
}

func discard(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}
