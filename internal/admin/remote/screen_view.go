package remote

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type screenControlMsg struct {
	stream *client.Stream
	frame  protocol.ScreenFrame
}

type screenSession struct {
	b     *Handler
	d     protocol.Device
	scope *state.ViewScope
	rc    *adminmedia.RemoteCanvas
	vp    *container.Scroll
	body  *fyne.Container

	status     *widget.Label
	onSave     func(string)
	zoomed     bool
	mu         sync.Mutex
	stream     *client.Stream
	displays   []protocol.Display
	lastMove   time.Time
	latestImg  image.Image
	lastClip   string
	controlOn  bool
	syncClip   bool
	dispID     int
	layoutVal  string
	fpsVal     int
	qualityVal int
	scaleVal   float64
	compVal    string
	userFPS    bool
	inPreset   bool

	sendCh        chan screenControlMsg
	moveCh        chan struct{}
	moveMu        sync.Mutex
	pendingMove   screenControlMsg
	hasMove       bool
	ackCh         chan *client.Stream
	pendingAckSeq atomic.Uint64

	rec        *adminmedia.VideoSegmentRecorder
	autoRecord atomic.Bool
	recBtn     *widget.Button

	dispSelect   *widget.Select
	layoutSelect *widget.Select
	fpsSelect    *widget.Select
	qualSelect   *widget.Select
	scaleSelect  *widget.Select
	compSelect   *widget.Select
}

func (b *Handler) screenView(d protocol.Device) state.SessionView {
	sv, _ := b.screenViewWithControl(d, nil, true)
	return sv
}

func (b *Handler) screenViewWithControl(d protocol.Device, onSave func(string), showSysAudio bool) (state.SessionView, *mediaViewControl) {
	rc := adminmedia.NewRemoteCanvas()
	vp := container.NewScroll(rc)
	s := &screenSession{
		b:          b,
		d:          d,
		scope:      state.NewScope(),
		rc:         rc,
		vp:         vp,
		body:       container.NewStack(vp),
		status:     widget.NewLabel("Connecting to display…"),
		onSave:     onSave,
		controlOn:  true,
		layoutVal:  "single",
		fpsVal:     30,
		qualityVal: 75,
		scaleVal:   0.75,
		compVal:    "jpeg",
		sendCh:     make(chan screenControlMsg, 128),
		moveCh:     make(chan struct{}, 1),
		ackCh:      make(chan *client.Stream, 1),
		rec:        adminmedia.NewVideoSegmentRecorder(d.Host, "screen", 15),
	}
	s.scope.Add(s.stopRec)
	s.startControlLoop()
	s.wireCanvasInput()

	toolbar := s.buildToolbar(showSysAudio)
	go s.streamLoop()

	footer := container.NewHScroll(s.status)
	content := container.NewBorder(container.NewHScroll(toolbar), footer, nil, nil, s.body)
	ctrl := &mediaViewControl{
		setAutoRecord: func(on bool) {
			s.autoRecord.Store(on)
			if on {
				s.startRec()
			} else {
				s.stopRec()
			}
		},
		snapshot:    s.takeSnapshot,
		isRecording: s.rec.Active,
	}
	return state.SessionView{Scope: s.scope, Content: content}, ctrl
}

func (s *screenSession) resizeView() {
	size := fyne.NewSize(1, 1)
	if s.zoomed && s.rc.Img.Image != nil {
		b := s.rc.Img.Image.Bounds()
		size = fyne.NewSize(float32(b.Dx()), float32(b.Dy()))
	}
	if s.rc.Img.MinSize() != size {
		s.rc.Img.SetMinSize(size)
		s.rc.Refresh()
		s.vp.Refresh()
	}
}

func (s *screenSession) startControlLoop() {
	go func() {
		flushAck := func() {
			select {
			case st := <-s.ackCh:
				seq := s.pendingAckSeq.Load()
				if seq > 0 && st != nil {
					if st.WriteJSONTimeout(protocol.ScreenFrame{Kind: "ack", Seq: seq}, 5*time.Second) != nil {
						st.Close()
					}
				}
			default:
			}
		}
		for {
			flushAck()
			select {
			case <-s.scope.Done:
				return
			case st := <-s.ackCh:
				seq := s.pendingAckSeq.Load()
				if seq > 0 && st != nil {
					if st.WriteJSONTimeout(protocol.ScreenFrame{Kind: "ack", Seq: seq}, 5*time.Second) != nil {
						st.Close()
					}
				}
			case c := <-s.sendCh:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
			case <-s.moveCh:
				s.moveMu.Lock()
				has := s.hasMove
				c := s.pendingMove
				s.hasMove = false
				s.moveMu.Unlock()
				if has && c.stream != nil {
					if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
						c.stream.Close()
					}
				}
			}
		}
	}()
}

func (s *screenSession) queueAck(st *client.Stream, seq uint64) {
	if seq == 0 || st == nil {
		return
	}
	s.pendingAckSeq.Store(seq)
	select {
	case s.ackCh <- st:
	default:
	}
}

func (s *screenSession) send(f protocol.ScreenFrame) {
	s.mu.Lock()
	st := s.stream
	s.mu.Unlock()
	if st == nil {
		return
	}
	if f.Kind == "mouse" && f.Action == "move" {
		s.moveMu.Lock()
		s.pendingMove = screenControlMsg{st, f}
		s.hasMove = true
		s.moveMu.Unlock()
		select {
		case s.moveCh <- struct{}{}:
		default:
		}
		return
	}
	select {
	case s.sendCh <- screenControlMsg{st, f}:
	default:
		st.Close()
	}
}

func (s *screenSession) sendConfig() {
	if s.inPreset {
		return
	}
	s.rc.Img.ScaleMode = canvas.ImageScaleFastest
	if s.compVal == "png" {
		s.rc.Img.ScaleMode = canvas.ImageScaleSmooth
	}
	s.send(protocol.ScreenFrame{
		Kind: "config", MediaV2: true, Tiles: true,
		Display:       s.dispID,
		Layout:        s.layoutVal,
		FPS:           s.fpsVal,
		Quality:       s.qualityVal,
		Scale:         s.scaleVal,
		Compression:   s.compVal,
		SyncClipboard: s.syncClip,
	})
}

func (s *screenSession) wireCanvasInput() {
	s.rc.OnFocus = func() {
		s.sendConfig()
		s.rc.Img.Refresh()
	}
	s.rc.OnMouse = func(action string, x, y float64, button string) {
		if !s.controlOn {
			return
		}
		if action == "move" {
			now := time.Now()
			if now.Sub(s.lastMove) < 8*time.Millisecond {
				return
			}
			s.lastMove = now
		}
		s.send(protocol.ScreenFrame{Kind: "mouse", Display: s.dispID, Action: action, X: x, Y: y, Button: button})
	}
	s.rc.OnScroll = func(x, y, dx, dy float64) {
		if s.controlOn {
			s.send(protocol.ScreenFrame{Kind: "scroll", Display: s.dispID, X: x, Y: y, DeltaX: dx, DeltaY: dy})
		}
	}
	s.rc.OnRune = func(r rune) {
		if s.controlOn {
			s.send(protocol.ScreenFrame{Kind: "key", Action: "char", Text: string(r)})
		}
	}
	s.rc.OnKey = func(action string, key fyne.KeyName, mods []string) {
		if s.controlOn {
			s.send(protocol.ScreenFrame{Kind: "key", Action: action, Key: string(key), Modifiers: mods})
		}
	}
}

func (s *screenSession) notifySave(msg string) {
	s.scope.Update(func() { s.status.SetText(msg) })
	if s.onSave != nil {
		s.onSave(msg)
	}
}

func (s *screenSession) takeSnapshot() (string, error) {
	s.mu.Lock()
	im := s.latestImg
	s.mu.Unlock()
	path, err := adminmedia.SaveSnapshotImage(s.d.Host, "screen", im)
	if err != nil {
		s.notifySave("Snapshot failed: " + err.Error())
		return "", err
	}
	s.notifySave("Saved screenshot: " + filepath.Base(path))
	return path, nil
}

func formatDisplayLabel(idx int, disp protocol.Display) string {
	name := strings.TrimSpace(disp.Name)
	if name == "" || strings.HasPrefix(name, `\\.\DISPLAY`) {
		name = fmt.Sprintf("Display %d", idx+1)
	}
	if disp.Primary {
		return fmt.Sprintf("%s (Primary, %dx%d)", name, disp.Width, disp.Height)
	}
	return fmt.Sprintf("%s (%dx%d)", name, disp.Width, disp.Height)
}
