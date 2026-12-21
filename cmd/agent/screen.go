package main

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
	"sync/atomic"
	"time"

	"noduno/internal/client"
	"noduno/internal/configuration"
	"noduno/internal/protocol"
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
	if nx < 0 {
		nx = 0
	} else if nx > 1 {
		nx = 1
	}
	if ny < 0 {
		ny = 0
	} else if ny > 1 {
		ny = 1
	}
	px := nx * float64(m.totalW)
	py := ny * float64(m.totalH)

	// First check exact tile hit.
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

	// If in letterbox/dead space between mismatched monitor heights/widths, clamp to nearest tile.
	bestIdx := 0
	bestDist := 1e18
	for i, t := range m.tiles {
		cx := px
		if cx < float64(t.x0) {
			cx = float64(t.x0)
		} else if cx > float64(t.x1) {
			cx = float64(t.x1)
		}
		cy := py
		if cy < float64(t.y0) {
			cy = float64(t.y0)
		} else if cy > float64(t.y1) {
			cy = float64(t.y1)
		}
		dx, dy := px-cx, py-cy
		d := dx*dx + dy*dy
		if d < bestDist {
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
	lx := (px - float64(t.x0)) / w
	ly := (py - float64(t.y0)) / h
	if lx < 0 {
		lx = 0
	} else if lx > 1 {
		lx = 1
	}
	if ly < 0 {
		ly = 0
	} else if ly > 1 {
		ly = 1
	}
	return t.displayID, lx, ly, true
}

type screenConfig struct {
	mu            sync.Mutex
	display       int
	layout        string // "single", "side_by_side", "stacked", "grid"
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
	disp := c.display
	lay := c.layout
	multi := c.multi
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
		s := f.Scale
		if s < 0.25 {
			s = 0.25
		} else if s > 1.0 {
			s = 1.0
		}
		c.scale = s
	}
	if f.Compression == "jpeg" || f.Compression == "png" {
		c.compression = f.Compression
	}
	return fpsChanged
}

func nativeScreen(conn *client.Stream) {
	if err := desktopAccessError(); err != nil {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = conn.WriteJSON(protocol.ScreenFrame{Kind: "error", Unavailable: true, Error: err.Error()})
		return
	}
	defer client.InteractiveStream()()
	displays := listDisplays()
	primary := 0
	for _, d := range displays {
		if d.Primary {
			primary = d.ID
			break
		}
	}
	if primary == 0 && len(displays) > 0 {
		primary = displays[0].ID
	}

	var writeMu sync.Mutex
	sendFrame := func(f protocol.ScreenFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(f)
	}
	sendMedia := func(mf client.MediaFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMediaFrame(mf)
	}

	if err := sendFrame(protocol.ScreenFrame{Kind: "displays", Displays: displays, Display: primary}); err != nil {
		return
	}

	cfg := &screenConfig{
		display:     primary,
		layout:      "single",
		fps:         30,
		quality:     72,
		scale:       0.75,
		compression: "jpeg",
	}

	flow := mediaFlow{direct: conn.IsDirect()}
	var extended, tiles atomic.Bool

	done := make(chan struct{})
	stop := sync.OnceFunc(func() { close(done) })
	defer stop()
	fpsUpdate := make(chan struct{}, 1)

	// Read incoming control, ACK, input, and clipboard frames from admin.
	go func() {
		defer func() { _ = conn.Close() }()
		defer stop()
		for {
			var frame protocol.ScreenFrame
			if err := conn.ReadJSON(&frame); err != nil {
				return
			}
			switch frame.Kind {
			case "ack":
				if frame.Seq > flow.ack.Load() {
					flow.ack.Store(frame.Seq)
				}
			case "config":
				before := cfg.visual()
				cfg.apply(frame)
				if before == cfg.visual() && extended.Load() == frame.MediaV2 && tiles.Load() == frame.Tiles {
					continue
				}
				tiles.Store(frame.Tiles)
				extended.Store(frame.MediaV2)
				select {
				case fpsUpdate <- struct{}{}:
				default:
				}
			case "displays":
				disp, _, _, _, _, _ := cfg.snapshot()
				_ = sendFrame(protocol.ScreenFrame{Kind: "displays", Displays: listDisplays(), Display: disp})
			case "mouse":
				if !screenInputTrusted() {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: "Remote input requires macOS Accessibility permission (System Settings -> Privacy & Security -> Accessibility)"})
					continue
				}
				disp, mx, my := cfg.resolveInput(frame.Display, frame.X, frame.Y)
				screenMouse(disp, frame.Action, mx, my, frame.Button)
			case "scroll":
				if !screenInputTrusted() {
					continue
				}
				disp, mx, my := cfg.resolveInput(frame.Display, frame.X, frame.Y)
				screenScroll(disp, mx, my, frame.DeltaX, frame.DeltaY)
			case "key":
				if !screenInputTrusted() {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: "Remote input requires macOS Accessibility permission (System Settings -> Privacy & Security -> Accessibility)"})
					continue
				}
				screenKey(frame.Action, frame.Key, frame.Text, frame.Modifiers)
			case "clipboard":
				if len(frame.Clipboard) > configuration.MaxClipboardBytes {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: "clipboard text exceeds size limit"})
					continue
				}
				if err := setClipboardText(frame.Clipboard); err != nil {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
					continue
				}
				cfg.mu.Lock()
				cfg.lastClip = frame.Clipboard
				cfg.mu.Unlock()
			}
		}
	}()

	// Clipboard monitor.
	go func() {
		tick := time.NewTicker(600 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				cfg.mu.Lock()
				enabled := cfg.syncClipboard
				cfg.mu.Unlock()
				if !enabled {
					continue
				}
				text := getClipboardText()
				if text == "" || len(text) > configuration.MaxClipboardBytes {
					continue
				}
				cfg.mu.Lock()
				changed := cfg.syncClipboard && text != cfg.lastClip
				if changed {
					cfg.lastClip = text
				}
				cfg.mu.Unlock()
				if changed {
					if err := sendFrame(protocol.ScreenFrame{Kind: "clipboard", Clipboard: text}); err != nil {
						return
					}
				}
			}
		}
	}()

	// Screen capture loop.
	_, _, fps, _, _, _ := cfg.snapshot()
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()

	// Do not send a speculative full frame while the initial config is in transit.
	select {
	case <-done:
		return
	case <-fpsUpdate:
		_, _, fps, _, _, _ = cfg.snapshot()
		tick.Reset(time.Second / time.Duration(fps))
	case <-time.After(300 * time.Millisecond):
	}
	var lastHash uint64
	var prev *image.RGBA
	var lastKey time.Time
	var buf bytes.Buffer
	for {
		select {
		case <-done:
			return
		case <-fpsUpdate:
			_, _, fps, _, _, _ = cfg.snapshot()
			tick.Reset(time.Second / time.Duration(fps))
			prev = nil
			lastHash = 0
			lastKey = time.Time{}
			flow.next = time.Time{}
		case <-tick.C:
			start := time.Now()
			v2 := extended.Load()
			disp, lay, rate, quality, scale, comp := cfg.snapshot()
			if !flow.ready(start, rate, v2) {
				continue
			}
			quality, scale = screenEncoding(quality, scale, comp, flow.level, v2, lay != "" && lay != "single" && len(displays) > 1)
			m := client.MediaFrame{Format: comp, Dropped: flow.dropped}
			if v2 {
				m.Started = start.UnixMicro()
			}
			if lay == "" || lay == "single" {
				if resp, used, err := captureDisplayFast(disp, scale, quality, comp, lastHash, v2 && start.Sub(lastKey) < 15*time.Second, tiles.Load()); used {
					if err != nil {
						_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
						time.Sleep(500 * time.Millisecond)
						continue
					}
					if resp.Unchanged {
						continue
					}
					lastHash = resp.Hash
					m.Width, m.Height, m.Data, m.Seq = resp.Width, resp.Height, resp.JPEG, flow.advance(len(resp.JPEG))
					m.Patch, m.X, m.Y, m.EncodeUS = resp.Patch, resp.X, resp.Y, resp.EncodeUS
					m.CaptureUS = uint32(time.Since(start).Microseconds()) - m.EncodeUS
					if !m.Patch {
						lastKey = start
					}
					if sendMedia(m) != nil {
						return
					}
					continue
				}
			}
			var img image.Image
			var err error
			if lay != "" && lay != "single" {
				var cmap compositeMap
				img, cmap, err = captureMultiDisplay(lay, scale, comp)
				if err == nil {
					cfg.setMultiMap(cmap)
				}
			} else {
				img, err = captureDisplay(disp, scale)
			}
			if err != nil {
				_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
				time.Sleep(500 * time.Millisecond)
				continue
			}
			b := img.Bounds()
			m.Width, m.Height = b.Dx(), b.Dy()
			buf.Reset()
			rgba, ok := img.(*image.RGBA)
			if ok {
				img, m.Patch, m.X, m.Y = desktopRegion(prev, rgba, v2 && start.Sub(lastKey) < 15*time.Second, tiles.Load(), &buf)
				if img == nil {
					continue
				}
			}
			encStart := time.Now()
			m.CaptureUS = uint32(encStart.Sub(start).Microseconds())
			if comp == "png" {
				enc := png.Encoder{CompressionLevel: png.BestSpeed}
				err = enc.Encode(&buf, img)
			} else {
				err = encodeFastJPEG(&buf, img, quality)
			}
			if err != nil {
				_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
				continue
			}
			m.EncodeUS = uint32(time.Since(encStart).Microseconds())
			m.Data, m.Seq = buf.Bytes(), flow.advance(buf.Len())
			if sendMedia(m) != nil {
				return
			}
			prev = rgba
			if !m.Patch {
				lastKey = start
			}
		}
	}
}

var screenSeed = maphash.MakeSeed()

func captureScreenSnapshot(maxW, quality int) ([]byte, error) {
	if err := desktopAccessError(); err != nil {
		return nil, err
	}
	if maxW <= 0 {
		maxW = 640
	}
	if quality <= 0 || quality > 100 {
		quality = 78
	}
	displays := listDisplays()
	primaryID := 0
	primaryW := 0
	for _, d := range displays {
		if d.Primary {
			primaryID = d.ID
			primaryW = d.Width
			break
		}
	}
	if primaryID == 0 && len(displays) > 0 {
		primaryID = displays[0].ID
		primaryW = displays[0].Width
	}
	scale := 0.5
	if primaryW > 0 {
		scale = float64(maxW) / float64(primaryW)
		if scale > 1.0 {
			scale = 1.0
		} else if scale < 0.25 {
			scale = 0.25
		}
	}
	if resp, used, err := captureDisplayFast(primaryID, scale, quality, "jpeg", 0, false, false); used {
		if err != nil {
			return nil, err
		}
		return resp.JPEG, nil
	}
	img, err := captureDisplay(primaryID, scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := encodeFastJPEG(&buf, img, quality); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func hashImage(img image.Image) uint64 {
	if rgba, ok := img.(*image.RGBA); ok {
		return maphash.Bytes(screenSeed, rgba.Pix) ^ uint64(rgba.Rect.Dx())<<32 ^ uint64(rgba.Rect.Dy())
	}
	// A zero hash disables suppression for unrecognized pixel layouts.
	return 0
}

// PNG is an explicit lossless request. Backpressure may reduce cadence,
// but must never override the selected resolution or introduce JPEG.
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
			if b.Dx() > maxW {
				maxW = b.Dx()
			}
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
			if b.Dx() > cellW {
				cellW = b.Dx()
			}
			if b.Dy() > cellH {
				cellH = b.Dy()
			}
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
	default: // side_by_side
		totalW, maxH := 0, 0
		for _, t := range tiles {
			b := t.img.Bounds()
			totalW += b.Dx()
			if b.Dy() > maxH {
				maxH = b.Dy()
			}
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
	disps := listDisplays()
	if len(disps) == 0 {
		return nil, compositeMap{}, fmt.Errorf("no displays available")
	}
	// Deterministic left-to-right, top-to-bottom ordering so monitors never swap sides.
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
			im, err = captureDisplay(d.ID, scale)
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
