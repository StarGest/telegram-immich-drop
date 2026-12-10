package faces

import (
	"image"
	"image/color"
	"strconv"

	"golang.org/x/image/draw"
)

const (
	MaxTiles = 9
	// a list page shows this many people
	SheetTiles = 6

	gap     = 8
	cmpCell = 232
	// the whole sheet is three cells wide
	cmpWidth = 3*cmpCell + 4*gap
	badge    = 46

	// merge check layout: a 3x3 cluster grid on the left, the target panel on the right
	mergeCell   = 236
	mergeGap    = 4
	mergeBorder = 6
	mergePanel  = 300
	mergeHead   = 44
	mergeFoot   = 34
	// text width inside the right panel, the cover is a bit wider than this
	mergeText = mergePanel - 36
)

var (
	bgColor     = color.RGBA{0x1e, 0x1e, 0x1e, 0xff}
	keepBand    = color.RGBA{0x12, 0xa8, 0x4a, 0xff}
	mergeBand   = color.RGBA{0xe8, 0x6a, 0x00, 0xff}
	warnBand    = color.RGBA{0xb7, 0x1c, 0x1c, 0xff}
	keepInk     = color.RGBA{0x0b, 0x3d, 0x1c, 0xff}
	badgeColor  = color.RGBA{0x10, 0x10, 0x10, 0xd8}
	missingTile = color.RGBA{0x33, 0x33, 0x33, 0xff}
	starColor   = color.RGBA{0xff, 0xc1, 0x07, 0xff}
)

func rowCounts(n int) []int {
	switch n {
	case 1:
		return []int{1}
	case 2:
		return []int{2}
	case 3:
		return []int{3}
	case 4:
		return []int{2, 2}
	case 5:
		return []int{3, 2}
	case 6:
		return []int{3, 3}
	case 7:
		return []int{4, 3}
	case 8:
		return []int{4, 4}
	case 9:
		return []int{3, 3, 3}
	}
	return nil
}

// lays n square tiles out in rows, short rows are centered
func gridRects(n, width, cellCap int) (rects []image.Rectangle, w, h int) {
	rows := rowCounts(n)
	if rows == nil {
		return nil, 0, 0
	}
	cols := rows[0]
	cell := min((width-gap*(cols-1))/cols, cellCap)
	w = cols*cell + gap*(cols-1)
	h = len(rows)*cell + gap*(len(rows)-1)

	y := 0
	for _, k := range rows {
		rowW := k*cell + gap*(k-1)
		x := (w - rowW) / 2
		for range k {
			rects = append(rects, image.Rect(x, y, x+cell, y+cell))
			x += cell + gap
		}
		y += cell + gap
	}
	return rects, w, h
}

func fill(dst *image.RGBA, r image.Rectangle, c color.Color) {
	draw.Draw(dst, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

// scales the tile to cover r, a non square cover is cut in the middle
func put(dst *image.RGBA, r image.Rectangle, tile image.Image) {
	if tile == nil {
		fill(dst, r, missingTile)
		return
	}
	src := tile.Bounds()
	if w, h := src.Dx(), src.Dy(); w != h {
		side := min(w, h)
		x0 := src.Min.X + (w-side)/2
		y0 := src.Min.Y + (h-side)/2
		src = image.Rect(x0, y0, x0+side, y0+side)
	}
	draw.CatmullRom.Scale(dst, r, tile, src, draw.Src, nil)
}

// CoverMark frames a face and puts a star on it, the grid uses the same mark for the cover
func CoverMark(img image.Image, width int) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	frameRect(dst, dst.Bounds(), width, starColor)
	drawStar(dst, dst.Bounds())
	return dst
}

// Fit turns any picture into a side x side square, the immich person cover is small and not always square
func Fit(img image.Image, side int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	put(dst, dst.Bounds(), img)
	return dst
}

// CompareLabels holds every text the merge check prints, all of them come from the locale
type CompareLabels struct {
	Merge   string
	Stays   string
	Name    string
	Count   string
	Note    string
	Warning string
}

// Compare puts the cluster faces on the left and the target on the right, the red strip reminds that a merge cannot be undone
func Compare(target, source []image.Image, l CompareLabels) image.Image {
	target = target[:min(len(target), 3)]
	source = source[:min(len(source), MaxTiles)]
	if len(target) == 0 || len(source) == 0 {
		return nil
	}
	gridW := 3*mergeCell + 2*mergeGap
	rects, gw, gh := gridRects(len(source), gridW, mergeCell)
	if rects == nil {
		return nil
	}

	lines, size := wrapText(l.Name, mergeText, 30, 12)
	note, ns := wrapText(l.Note, mergeText, 26, 18)
	small := (mergePanel - 24) / 2
	panelH := 328 + len(lines)*(int(size)+8) + 42 + len(note)*(int(ns)+8) + 8
	if len(target) > 1 {
		panelH += small + 16
	}

	leftW := gridW + 2*mergeBorder
	w := leftW + mergePanel
	// a short cluster must not cut the target panel, the name is what the user checks
	h := max(mergeHead+gh, panelH) + mergeFoot
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(dst, dst.Bounds(), bgColor)

	// one orange area behind the grid, the gaps between the faces show it
	fill(dst, image.Rect(0, 0, leftW, h-mergeFoot), mergeBand)
	drawText(dst, image.Rect(0, 0, leftW, mergeHead), l.Merge, 24, color.Black, true)
	off := image.Pt(mergeBorder+(gridW-gw)/2, mergeHead)
	for i, r := range rects {
		put(dst, r.Add(off), source[i])
	}

	pr := image.Rect(leftW, 0, w, h-mergeFoot)
	fill(dst, pr, keepBand)
	x := leftW + 18
	put(dst, image.Rect(leftW+8, 8, leftW+8+284, 292), target[0])

	y := 300
	drawText(dst, image.Rect(x, y, x+mergeText, y+26), l.Stays, 18, color.Black, false)
	y += 28
	y = drawWrapped(dst, x, y, mergeText, lines, size, color.Black) + 2
	drawText(dst, image.Rect(x, y, x+mergeText, y+28), l.Count, 20, keepInk, false)
	y += 40

	if len(target) > 1 {
		put(dst, image.Rect(pr.Min.X+8, y, pr.Min.X+8+small, y+small), target[1])
		if len(target) > 2 {
			put(dst, image.Rect(pr.Min.X+16+small, y, pr.Min.X+16+2*small, y+small), target[2])
		}
		y += small + 16
	}

	drawWrapped(dst, x, y, mergeText, note, ns, keepInk)

	fill(dst, image.Rect(0, h-mergeFoot, w, h), warnBand)
	drawText(dst, image.Rect(0, h-mergeFoot, w, h), l.Warning, 22, color.White, true)
	return dst
}

func numberBadge(dst *image.RGBA, cell image.Rectangle, n int) {
	r := image.Rect(cell.Min.X+6, cell.Min.Y+6, cell.Min.X+6+badge, cell.Min.Y+6+badge)
	draw.Draw(dst, r, &image.Uniform{C: badgeColor}, image.Point{}, draw.Over)
	drawText(dst, r, strconv.Itoa(n), 30, color.White, true)
}

// Sheet shows a page of people as numbered covers, the numbers match the buttons. nil tiles stay grey
func Sheet(tiles []image.Image, first int) image.Image {
	tiles = tiles[:min(len(tiles), SheetTiles)]
	rects, w, h := gridRects(len(tiles), cmpWidth-2*gap, cmpCell)
	if rects == nil {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w+2*gap, h+2*gap))
	fill(dst, dst.Bounds(), bgColor)
	for i, r := range rects {
		r = r.Add(image.Pt(gap, gap))
		put(dst, r, tiles[i])
		numberBadge(dst, r, first+i)
	}
	return dst
}

// Grid draws a card page as square faces, cols is 2 or 3. labels match the buttons, 0 marks the cover with a frame and a star
func Grid(tiles []image.Image, cols int, labels []int) image.Image {
	tiles = tiles[:min(len(tiles), MaxTiles)]
	if len(tiles) == 0 || cols < 1 {
		return nil
	}
	rows := (len(tiles) + cols - 1) / cols
	cell := (cmpWidth - gap*(cols-1)) / cols
	w := cols*cell + gap*(cols-1)
	h := rows*cell + gap*(rows-1)
	dst := image.NewRGBA(image.Rect(0, 0, w+2*gap, h+2*gap))
	fill(dst, dst.Bounds(), bgColor)

	for i, tile := range tiles {
		x := gap + (i%cols)*(cell+gap)
		y := gap + (i/cols)*(cell+gap)
		r := image.Rect(x, y, x+cell, y+cell)
		put(dst, r, tile)
		switch {
		case i >= len(labels):
		case labels[i] == 0:
			frameRect(dst, r.Inset(-2), 5, starColor)
			drawStar(dst, r.Inset(-2))
		default:
			numberBadge(dst, r, labels[i])
		}
	}
	return dst
}

func frameRect(dst *image.RGBA, r image.Rectangle, w int, c color.Color) {
	fill(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+w), c)
	fill(dst, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y), c)
	fill(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Max.Y), c)
	fill(dst, image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Max.Y), c)
}

func fillPoly(dst *image.RGBA, pts []image.Point, c color.Color) {
	minX, minY, maxX, maxY := pts[0].X, pts[0].Y, pts[0].X, pts[0].Y
	for _, p := range pts {
		minX, minY = min(minX, p.X), min(minY, p.Y)
		maxX, maxY = max(maxX, p.X), max(maxY, p.Y)
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			in := false
			for i, j := 0, len(pts)-1; i < len(pts); j, i = i, i+1 {
				a, b := pts[i], pts[j]
				if (a.Y > y) != (b.Y > y) && x < (b.X-a.X)*(y-a.Y)/(b.Y-a.Y)+a.X {
					in = !in
				}
			}
			if in {
				dst.Set(x, y, c)
			}
		}
	}
}

// marks the cover: a dark tile with a star in the top left corner
func drawStar(dst *image.RGBA, cell image.Rectangle) {
	r := image.Rect(cell.Min.X+8, cell.Min.Y+8, cell.Min.X+8+badge, cell.Min.Y+8+badge)
	fill(dst, r, badgeColor)
	cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	fillPoly(dst, []image.Point{
		{cx, cy - 16}, {cx + 4, cy - 5}, {cx + 16, cy - 5}, {cx + 7, cy + 2},
		{cx + 10, cy + 14}, {cx, cy + 7}, {cx - 10, cy + 14}, {cx - 7, cy + 2},
		{cx - 16, cy - 5}, {cx - 4, cy - 5},
	}, starColor)
}

// PickSpread takes k indexes evenly spread over n items, so a time sorted list is covered end to end
func PickSpread(n, k int) []int {
	if n <= k {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, k)
	for i := range out {
		out[i] = (2*i + 1) * n / (2 * k)
	}
	return out
}
