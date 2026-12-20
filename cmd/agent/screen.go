package main

import (
	"bytes"
	"fmt"
	"hash/maphash"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"

	"sync"
	"sync/atomic"
	"time"

	"noduno/internal/client"
	"noduno/internal/configuration"
	"noduno/internal/protocol"
)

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
				disp, _, _, _, _, _ := cfg.snapshot()
				if frame.Display > 0 {
					disp = frame.Display
				}
				screenMouse(disp, frame.Action, frame.X, frame.Y, frame.Button)
			case "scroll":
				if !screenInputTrusted() {
					continue
				}
				disp, _, _, _, _, _ := cfg.snapshot()
				if frame.Display > 0 {
					disp = frame.Display
				}
				screenScroll(disp, frame.X, frame.Y, frame.DeltaX, frame.DeltaY)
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
				img, err = captureMultiDisplay(lay, scale, comp)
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

func captureMultiDisplay(layout string, scale float64, codec string) (image.Image, error) {
	disps := listDisplays()
	if len(disps) == 0 {
		return nil, fmt.Errorf("no displays available")
	}
	var imgs []image.Image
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
			imgs = append(imgs, im)
		}
	}
	if len(imgs) == 0 {
		return nil, fmt.Errorf("failed to capture displays")
	}
	if len(imgs) == 1 {
		return imgs[0], nil
	}
	switch layout {
	case "stacked":
		maxW, totalH := 0, 0
		for _, im := range imgs {
			b := im.Bounds()
			if b.Dx() > maxW {
				maxW = b.Dx()
			}
			totalH += b.Dy()
		}
		dst := image.NewRGBA(image.Rect(0, 0, maxW, totalH))
		y := 0
		for _, im := range imgs {
			b := im.Bounds()
			draw.Draw(dst, image.Rect(0, y, b.Dx(), y+b.Dy()), im, b.Min, draw.Src)
			y += b.Dy()
		}
		return dst, nil
	case "grid":
		cols := 2
		rows := (len(imgs) + 1) / 2
		cellW, cellH := 0, 0
		for _, im := range imgs {
			b := im.Bounds()
			if b.Dx() > cellW {
				cellW = b.Dx()
			}
			if b.Dy() > cellH {
				cellH = b.Dy()
			}
		}
		dst := image.NewRGBA(image.Rect(0, 0, cellW*cols, cellH*rows))
		for i, im := range imgs {
			r, c := i/cols, i%cols
			b := im.Bounds()
			draw.Draw(dst, image.Rect(c*cellW, r*cellH, c*cellW+b.Dx(), r*cellH+b.Dy()), im, b.Min, draw.Src)
		}
		return dst, nil
	default: // side_by_side
		totalW, maxH := 0, 0
		for _, im := range imgs {
			b := im.Bounds()
			totalW += b.Dx()
			if b.Dy() > maxH {
				maxH = b.Dy()
			}
		}
		dst := image.NewRGBA(image.Rect(0, 0, totalW, maxH))
		x := 0
		for _, im := range imgs {
			b := im.Bounds()
			draw.Draw(dst, image.Rect(x, 0, x+b.Dx(), b.Dy()), im, b.Min, draw.Src)
			x += b.Dx()
		}
		return dst, nil
	}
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
