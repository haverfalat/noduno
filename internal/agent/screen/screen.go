package screen

import (
	"bytes"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	agentflow "noduno/internal/agent/flow"
	"noduno/internal/agent/ipc"
	"noduno/pkg/client"
	"noduno/pkg/core/configuration"
	"noduno/pkg/media/codec"
	"noduno/pkg/protocol"
)

func Serve(conn *client.Stream) {
	if IsHeadless() {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = conn.WriteJSON(protocol.ScreenFrame{Kind: "error", Unavailable: true, Error: "Headless server: no display attached"})
		return
	}
	if err := ipc.DesktopAccessError(); err != nil {
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = conn.WriteJSON(protocol.ScreenFrame{Kind: "error", Unavailable: true, Error: err.Error()})
		return
	}
	defer client.InteractiveStream()()
	displays := ListDisplays()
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

	flow := agentflow.Controller{Direct: conn.IsDirect()}
	var extended, tiles atomic.Bool

	done := make(chan struct{})
	stop := sync.OnceFunc(func() { close(done) })
	defer stop()
	fpsUpdate := make(chan struct{}, 1)

	type mouseMoveEvt struct {
		disp   int
		mx, my float64
	}
	var moveMu sync.Mutex
	var pendingMove mouseMoveEvt
	var hasPendingMove bool
	moveSig := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-moveSig:
				moveMu.Lock()
				ok := hasPendingMove
				mv := pendingMove
				hasPendingMove = false
				moveMu.Unlock()
				if ok {
					screenMouse(mv.disp, "move", mv.mx, mv.my, "")
				}
			}
		}
	}()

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
				if frame.Seq > flow.Ack.Load() {
					flow.Ack.Store(frame.Seq)
				}
			case "keyframe":
				select {
				case fpsUpdate <- struct{}{}:
				default:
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
				_ = sendFrame(protocol.ScreenFrame{Kind: "displays", Displays: ListDisplays(), Display: disp})
			case "mouse":
				if !screenInputTrusted() {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: "Remote input requires macOS Accessibility permission (System Settings -> Privacy & Security -> Accessibility)"})
					continue
				}
				disp, mx, my := cfg.resolveInput(frame.Display, frame.X, frame.Y)
				if frame.Action == "move" {
					moveMu.Lock()
					pendingMove = mouseMoveEvt{disp: disp, mx: mx, my: my}
					hasPendingMove = true
					moveMu.Unlock()
					select {
					case moveSig <- struct{}{}:
					default:
					}
					continue
				}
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
				if err := SetClipboardText(frame.Clipboard); err != nil {
					_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
					continue
				}
				cfg.mu.Lock()
				cfg.lastClip = frame.Clipboard
				cfg.mu.Unlock()
			}
		}
	}()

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
				text := GetClipboardText()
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

	_, _, fps, _, _, _ := cfg.snapshot()
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()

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
	var tileScratch *image.RGBA
	var lastKey time.Time
	var buf bytes.Buffer
	var pngEncoder codec.PNGStreamEncoder
	var h264Enc h264StreamEncoder
	defer h264Enc.Close()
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
			flow.Next = time.Time{}
			h264Enc.Reset()
		case <-tick.C:
			start := time.Now()
			v2 := extended.Load()
			disp, lay, rate, quality, scale, comp := cfg.snapshot()
			if !flow.Ready(start, rate, v2) {
				continue
			}
			quality, scale = screenEncoding(quality, scale, comp, flow.Level, v2, lay != "" && lay != "single" && len(displays) > 1)
			m := client.MediaFrame{Format: comp, Dropped: flow.Dropped}
			if v2 {
				m.Started = start.UnixMicro()
			}
			if (lay == "" || lay == "single") && comp != "h264" {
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
					m.Width, m.Height, m.Data, m.Seq = resp.Width, resp.Height, resp.JPEG, flow.Advance(len(resp.JPEG))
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
				img, err = CaptureDisplay(disp, scale)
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
			if comp == "h264" && ok {
				encStart := time.Now()
				m.CaptureUS = uint32(encStart.Sub(start).Microseconds())
				au, hw, hh, isKey, herr := h264Enc.Encode(rgba, rate, quality)
				if herr == nil {
					if len(au) == 0 {
						continue
					}
					m.Format = "h264"
					m.Width, m.Height = hw, hh
					m.Patch = !isKey
					m.EncodeUS = uint32(time.Since(encStart).Microseconds())
					m.Data, m.Seq = au, flow.Advance(len(au))
					if sendMedia(m) != nil {
						return
					}
					if isKey {
						lastKey = start
					}
					continue
				}
				// Graceful fallback to JPEG when ffmpeg is unavailable.
				m.Format = "jpeg"
				comp = "jpeg"
			}
			if ok {
				img, m.Patch, m.X, m.Y = DesktopRegionInto(prev, rgba, v2 && start.Sub(lastKey) < 10*time.Second, tiles.Load(), &buf, &tileScratch)
				if img == nil {
					prev = rgba
					continue
				}
			}
			encStart := time.Now()
			m.CaptureUS = uint32(encStart.Sub(start).Microseconds())
			if comp == "png" {
				err = pngEncoder.Encode(&buf, img)
			} else {
				err = codec.EncodeJPEG(&buf, img, quality)
			}
			if err != nil {
				_ = sendFrame(protocol.ScreenFrame{Kind: "error", Error: err.Error()})
				continue
			}
			m.EncodeUS = uint32(time.Since(encStart).Microseconds())
			m.Data, m.Seq = buf.Bytes(), flow.Advance(buf.Len())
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

func CaptureScreenSnapshot(maxW, quality int) ([]byte, error) {
	if IsHeadless() {
		return nil, fmt.Errorf("headless server: no display attached")
	}
	if err := ipc.DesktopAccessError(); err != nil {
		return nil, err
	}
	if maxW <= 0 {
		maxW = 640
	}
	if quality <= 0 || quality > 100 {
		quality = 78
	}
	displays := ListDisplays()
	if len(displays) > 1 {
		minX, minY := displays[0].X, displays[0].Y
		maxX, maxY := displays[0].X+displays[0].Width, displays[0].Y+displays[0].Height
		for _, d := range displays[1:] {
			if d.X < minX {
				minX = d.X
			}
			if d.Y < minY {
				minY = d.Y
			}
			if d.X+d.Width > maxX {
				maxX = d.X + d.Width
			}
			if d.Y+d.Height > maxY {
				maxY = d.Y + d.Height
			}
		}
		totalW := maxX - minX
		scale := 1.0
		if totalW > 0 && maxW > 0 {
			scale = float64(maxW) / float64(totalW)
			if scale > 1.0 {
				scale = 1.0
			} else if scale < 0.25 {
				scale = 0.25
			}
		}
		if img, _, err := captureMultiDisplay("all", scale, "jpeg"); err == nil && img != nil {
			var buf bytes.Buffer
			if err := codec.EncodeJPEG(&buf, img, quality); err == nil {
				return buf.Bytes(), nil
			}
		}
	}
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
	img, err := CaptureDisplay(primaryID, scale)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := codec.EncodeJPEG(&buf, img, quality); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func Mouse(displayID int, action string, nx, ny float64, button string) {
	screenMouse(displayID, action, nx, ny, button)
}

func Scroll(displayID int, x, y, dx, dy float64) {
	screenScroll(displayID, x, y, dx, dy)
}

func Key(action, key, text string, mods []string) {
	screenKey(action, key, text, mods)
}
