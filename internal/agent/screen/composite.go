package screen

import (
	"bytes"
	"fmt"
	"hash/maphash"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"sort"
	"sync"

	"noduno/pkg/protocol"
)

type compositeTile struct {
	displayID int
	x0, y0    int
	x1, y1    int
}

type compositeMap struct {
	totalW int
	totalH int
	tiles  []compositeTile
}

func (m compositeMap) resolve(nx, ny float64) (displayID int, localX, localY float64, ok bool) {
	if m.totalW <= 0 || m.totalH <= 0 || len(m.tiles) == 0 {
		return 0, 0, 0, false
	}
	nx = min(1, max(0, nx))
	ny = min(1, max(0, ny))
	px := nx * float64(m.totalW)
	py := ny * float64(m.totalH)

	for _, t := range m.tiles {
		w := float64(t.x1 - t.x0)
		h := float64(t.y1 - t.y0)
		if w <= 0 || h <= 0 {
			continue
		}
		if px >= float64(t.x0) && px <= float64(t.x1) && py >= float64(t.y0) && py <= float64(t.y1) {
			return t.displayID, (px - float64(t.x0)) / w, (py - float64(t.y0)) / h, true
		}
	}

	bestIdx := 0
	bestDist := 1e18
	for i, t := range m.tiles {
		cx := min(float64(t.x1), max(float64(t.x0), px))
		cy := min(float64(t.y1), max(float64(t.y0), py))
		dx, dy := px-cx, py-cy
		if d := dx*dx + dy*dy; d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	t := m.tiles[bestIdx]
	w := float64(t.x1 - t.x0)
	h := float64(t.y1 - t.y0)
	if w <= 0 || h <= 0 {
		return 0, 0, 0, false
	}
	return t.displayID, min(1, max(0, (px-float64(t.x0))/w)), min(1, max(0, (py-float64(t.y0))/h)), true
}

type screenConfig struct {
	mu            sync.Mutex
	display       int
	layout        string
	fps           int
	quality       int
	scale         float64
	compression   string
	lastClip      string
	syncClipboard bool
	multi         compositeMap
}

func (c *screenConfig) setMultiMap(m compositeMap) {
	c.mu.Lock()
	c.multi = m
	c.mu.Unlock()
}

func (c *screenConfig) resolveInput(frameDisplay int, nx, ny float64) (int, float64, float64) {
	c.mu.Lock()
	disp, lay, multi := c.display, c.layout, c.multi
	c.mu.Unlock()
	if lay != "" && lay != "single" {
		if id, lx, ly, ok := multi.resolve(nx, ny); ok {
			return id, lx, ly
		}
	}
	if frameDisplay > 0 {
		disp = frameDisplay
	}
	return disp, nx, ny
}

func (c *screenConfig) snapshot() (int, string, int, int, float64, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.display, c.layout, c.fps, c.quality, c.scale, c.compression
}

func (c *screenConfig) apply(f protocol.ScreenFrame) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	fpsChanged := false
	c.syncClipboard = f.SyncClipboard
	if f.Display > 0 {
		c.display = f.Display
	}
	if f.Layout == "single" || f.Layout == "side_by_side" || f.Layout == "stacked" || f.Layout == "grid" {
		c.layout = f.Layout
	}
	if f.FPS > 0 {
		fps := max(1, min(f.FPS, 60))
		if fps != c.fps {
			c.fps = fps
			fpsChanged = true
		}
	}
	if f.Quality > 0 {
		c.quality = max(10, min(f.Quality, 100))
	}
	if f.Scale > 0 {
		c.scale = min(1.0, max(0.25, f.Scale))
	}
	if f.Compression == "jpeg" || f.Compression == "png" || f.Compression == "h264" {
		c.compression = f.Compression
	}
	return fpsChanged
}

type visualConfig struct {
	display      int
	layout       string
	fps, quality int
	scale        float64
	codec        string
}

func (c *screenConfig) visual() visualConfig {
	d, l, f, q, s, m := c.snapshot()
	return visualConfig{d, l, f, q, s, m}
}

var screenSeed = maphash.MakeSeed()

func HashImage(img image.Image) uint64 {
	if rgba, ok := img.(*image.RGBA); ok {
		return maphash.Bytes(screenSeed, rgba.Pix) ^ uint64(rgba.Rect.Dx())<<32 ^ uint64(rgba.Rect.Dy())
	}
	return 0
}

func screenEncoding(quality int, scale float64, codec string, level int, adaptive, multiple bool) (int, float64) {
	if codec == "png" {
		return quality, scale
	}
	if quality >= 90 {
		quality = max(65, quality-level*5)
	} else {
		quality = max(min(quality, 35), quality-level*11)
	}
	if adaptive && level >= 3 {
		scale = max(.25, scale*.67)
	}
	if multiple {
		scale = max(.25, scale*.75)
	}
	return quality, scale
}

type capturedTile struct {
	id  int
	img image.Image
}

func composeMultiDisplay(layout string, tiles []capturedTile) (*image.RGBA, compositeMap) {
	if len(tiles) == 1 {
		b := tiles[0].img.Bounds()
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(dst, dst.Bounds(), tiles[0].img, b.Min, draw.Src)
		return dst, compositeMap{
			totalW: b.Dx(),
			totalH: b.Dy(),
			tiles:  []compositeTile{{displayID: tiles[0].id, x0: 0, y0: 0, x1: b.Dx(), y1: b.Dy()}},
		}
	}
	switch layout {
	case "stacked":
		maxW, totalH := 0, 0
		for _, t := range tiles {
			b := t.img.Bounds()
			maxW = max(maxW, b.Dx())
			totalH += b.Dy()
		}
		dst := image.NewRGBA(image.Rect(0, 0, maxW, totalH))
		cm := compositeMap{totalW: maxW, totalH: totalH, tiles: make([]compositeTile, 0, len(tiles))}
		y := 0
		for _, t := range tiles {
			b := t.img.Bounds()
			draw.Draw(dst, image.Rect(0, y, b.Dx(), y+b.Dy()), t.img, b.Min, draw.Src)
			cm.tiles = append(cm.tiles, compositeTile{displayID: t.id, x0: 0, y0: y, x1: b.Dx(), y1: y + b.Dy()})
			y += b.Dy()
		}
		return dst, cm
	case "grid":
		cols := 2
		rows := (len(tiles) + 1) / 2
		cellW, cellH := 0, 0
		for _, t := range tiles {
			b := t.img.Bounds()
			cellW = max(cellW, b.Dx())
			cellH = max(cellH, b.Dy())
		}
		dst := image.NewRGBA(image.Rect(0, 0, cellW*cols, cellH*rows))
		cm := compositeMap{totalW: cellW * cols, totalH: cellH * rows, tiles: make([]compositeTile, 0, len(tiles))}
		for i, t := range tiles {
			r, c := i/cols, i%cols
			b := t.img.Bounds()
			x0, y0 := c*cellW, r*cellH
			draw.Draw(dst, image.Rect(x0, y0, x0+b.Dx(), y0+b.Dy()), t.img, b.Min, draw.Src)
			cm.tiles = append(cm.tiles, compositeTile{displayID: t.id, x0: x0, y0: y0, x1: x0 + b.Dx(), y1: y0 + b.Dy()})
		}
		return dst, cm
	default:
		totalW, maxH := 0, 0
		for _, t := range tiles {
			b := t.img.Bounds()
			totalW += b.Dx()
			maxH = max(maxH, b.Dy())
		}
		dst := image.NewRGBA(image.Rect(0, 0, totalW, maxH))
		cm := compositeMap{totalW: totalW, totalH: maxH, tiles: make([]compositeTile, 0, len(tiles))}
		x := 0
		for _, t := range tiles {
			b := t.img.Bounds()
			draw.Draw(dst, image.Rect(x, 0, x+b.Dx(), b.Dy()), t.img, b.Min, draw.Src)
			cm.tiles = append(cm.tiles, compositeTile{displayID: t.id, x0: x, y0: 0, x1: x + b.Dx(), y1: b.Dy()})
			x += b.Dx()
		}
		return dst, cm
	}
}

func captureMultiDisplay(layout string, scale float64, codec string) (image.Image, compositeMap, error) {
	disps := ListDisplays()
	if len(disps) == 0 {
		return nil, compositeMap{}, fmt.Errorf("no displays available")
	}
	sort.Slice(disps, func(i, j int) bool {
		if disps[i].X != disps[j].X {
			return disps[i].X < disps[j].X
		}
		if disps[i].Y != disps[j].Y {
			return disps[i].Y < disps[j].Y
		}
		return disps[i].ID < disps[j].ID
	})
	var tiles []capturedTile
	for _, d := range disps {
		var im image.Image
		var err error
		if resp, used, e := captureDisplayFast(d.ID, scale, 80, codec, 0, false, false); used {
			err = e
			if err == nil {
				if codec == "png" {
					im, err = png.Decode(bytes.NewReader(resp.JPEG))
				} else {
					im, err = jpeg.Decode(bytes.NewReader(resp.JPEG))
				}
			}
		} else {
			im, err = CaptureDisplay(d.ID, scale)
		}
		if err == nil && im != nil {
			tiles = append(tiles, capturedTile{id: d.ID, img: im})
		}
	}
	if len(tiles) == 0 {
		return nil, compositeMap{}, fmt.Errorf("failed to capture displays")
	}
	dst, cm := composeMultiDisplay(layout, tiles)
	return dst, cm, nil
}
