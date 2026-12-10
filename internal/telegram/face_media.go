package telegram

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"

	"github.com/go-telegram/bot/models"

	"github.com/StarGest/telegram-immich-drop/internal/faces"
	"github.com/StarGest/telegram-immich-drop/internal/i18n"
	"github.com/StarGest/telegram-immich-drop/internal/immich"
)

const (
	faceCardSide  = 512
	faceTileSide  = 256
	faceFetchJobs = 4
	faceThumbKeep = 60
)

var errNoFace = errors.New("face not found on asset")

func portraitTile(ctx context.Context, c *immich.Client, personID string, a immich.PersonAsset, side int) (image.Image, error) {
	face, ok, err := c.FaceOf(ctx, a.ID, personID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errNoFace
	}
	img, err := c.PreviewImage(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	src := faces.Source{
		Box:  faces.Box{X1: face.X1, Y1: face.Y1, X2: face.X2, Y2: face.Y2},
		ImgW: face.ImageWidth,
		ImgH: face.ImageHeight,
	}
	return faces.Portrait(img, src, side), nil
}

// runs fn for every index with a few workers, a cancelled ctx skips what is left
func parallel(ctx context.Context, n int, fn func(i int)) {
	sem := make(chan struct{}, faceFetchJobs)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			fn(i)
		}()
	}
	wg.Wait()
}

// keeps the order and drops the assets that failed
func portraitTiles(ctx context.Context, c *immich.Client, personID string, assets []immich.PersonAsset) []image.Image {
	res := make([]image.Image, len(assets))
	parallel(ctx, len(assets), func(i int) {
		if tile, err := portraitTile(ctx, c, personID, assets[i], faceTileSide); err == nil {
			res[i] = tile
		}
	})

	out := make([]image.Image, 0, len(res))
	for _, tile := range res {
		if tile != nil {
			out = append(out, tile)
		}
	}
	return out
}

// keeps the order, a failed cover stays nil and the sheet draws a grey tile
func (t *Bot) personCovers(ctx context.Context, s *faceSession, people []immich.Person) []image.Image {
	res := make([]image.Image, len(people))
	var mu sync.Mutex
	parallel(ctx, len(people), func(i int) {
		id := people[i].ID
		mu.Lock()
		img, ok := s.thumbs[id]
		mu.Unlock()
		if ok {
			res[i] = img
			return
		}
		img, err := s.c.PersonThumbnail(ctx, id)
		if err != nil {
			t.logger.Debug("face person thumbnail failed", "err", err)
			return
		}
		res[i] = img
		mu.Lock()
		if len(s.thumbs) >= faceThumbKeep {
			clear(s.thumbs)
		}
		s.thumbs[id] = img
		mu.Unlock()
	})
	return res
}

func encodeFace(img image.Image) ([]byte, error) {
	return faces.EncodeJPEG(img, 85)
}

func sheetLabel(l *i18n.Locale, num int, p immich.Person, counts map[string]int) string {
	parts := []string{fmt.Sprint(num)}
	if p.Name != "" {
		parts = append(parts, truncateRunes(p.Name, 18))
	}
	if n, ok := counts[p.ID]; ok {
		parts = append(parts, fmt.Sprintf("%d %s", n, l.Plural("face.photo_plural", n)))
	}
	return strings.Join(parts, " · ")
}

// draws one page of people as numbered covers, buttons under it carry the same numbers
func (t *Bot) faceSheet(ctx context.Context, s *faceSession, items []immich.Person, from int, action string) ([]byte, [][]models.InlineKeyboardButton) {
	t.faceFillCounts(ctx, s, items)

	buttons := make([]models.InlineKeyboardButton, 0, len(items))
	for i, p := range items {
		buttons = append(buttons, models.InlineKeyboardButton{
			Text:         sheetLabel(s.l, from+i+1, p, s.counts),
			CallbackData: fmt.Sprintf("f:%s:%d", action, from+i),
		})
	}

	var photo []byte
	if img := faces.Sheet(t.personCovers(ctx, s, items), from+1); img != nil {
		data, err := encodeFace(img)
		if err != nil {
			t.logger.Warn("face sheet failed", "err", err)
		}
		photo = data
	}
	return photo, chunk(buttons, 2)
}
