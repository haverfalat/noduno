package main

import (
	"fmt"
	"image"
	"noduno/internal/transport"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

type remoteCanvas struct {
	widget.BaseWidget
	img       *canvas.Image
	onMouse   func(action string, x, y float64, button string)
	onScroll  func(x, y, dx, dy float64)
	onRune    func(r rune)
	onKey     func(action string, key fyne.KeyName, mods []string)
	onTopEdge func(nearTop bool)
	onFocus   func()
	focused   bool
	modMu     sync.Mutex
	modsHeld  map[string]bool
}

func newRemoteCanvas() *remoteCanvas {
	rc := &remoteCanvas{
		img:      canvas.NewImageFromImage(nil),
		modsHeld: make(map[string]bool),
	}
	rc.img.FillMode = canvas.ImageFillContain
	rc.img.ScaleMode = canvas.ImageScaleFastest
	rc.ExtendBaseWidget(rc)
	return rc
}

func (rc *remoteCanvas) setImage(im image.Image) {
	rc.img.Image = im
	rc.img.Refresh()
}

func (rc *remoteCanvas) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(rc.img))
}

func (rc *remoteCanvas) normalize(pos fyne.Position) (float64, float64, bool) {
	sz := rc.Size()
	if sz.Width <= 0 || sz.Height <= 0 || rc.img.Image == nil {
		return 0, 0, false
	}
	b := rc.img.Image.Bounds()
	iw, ih := float32(b.Dx()), float32(b.Dy())
	if iw <= 0 || ih <= 0 {
		return 0, 0, false
	}
	scale := min(sz.Width/iw, sz.Height/ih)
	dw, dh := iw*scale, ih*scale
	ox := (sz.Width - dw) / 2
	oy := (sz.Height - dh) / 2
	nx := float64(pos.X-ox) / float64(dw)
	ny := float64(pos.Y-oy) / float64(dh)
	if nx < 0 || nx > 1 || ny < 0 || ny > 1 {
		return 0, 0, false
	}
	return nx, ny, true
}

func mouseButtonName(b desktop.MouseButton) string {
	switch b {
	case desktop.MouseButtonSecondary:
		return "right"
	case desktop.MouseButtonTertiary:
		return "middle"
	default:
		return "left"
	}
}

func (rc *remoteCanvas) MouseIn(*desktop.MouseEvent) {}
func (rc *remoteCanvas) MouseOut()                   {}
func (rc *remoteCanvas) MouseMoved(e *desktop.MouseEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok {
		if rc.onTopEdge != nil {
			rc.onTopEdge(ny <= 0.035)
		}
		if rc.onMouse != nil {
			rc.onMouse("move", nx, ny, "")
		}
	}
}
func (rc *remoteCanvas) MouseDown(e *desktop.MouseEvent) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(rc); c != nil {
		c.Focus(rc)
	}
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.onMouse != nil {
		rc.onMouse("down", nx, ny, mouseButtonName(e.Button))
	}
}
func (rc *remoteCanvas) MouseUp(e *desktop.MouseEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.onMouse != nil {
		rc.onMouse("up", nx, ny, mouseButtonName(e.Button))
	}
}
func (rc *remoteCanvas) Dragged(e *fyne.DragEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.onMouse != nil {
		rc.onMouse("move", nx, ny, "")
	}
}
func (rc *remoteCanvas) DragEnd() {}
func (rc *remoteCanvas) Scrolled(e *fyne.ScrollEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.onScroll != nil {
		rc.onScroll(nx, ny, float64(e.Scrolled.DX), float64(e.Scrolled.DY))
	}
}
func (rc *remoteCanvas) FocusGained() {
	rc.focused = true
	if rc.onFocus != nil {
		rc.onFocus()
	}
}
func (rc *remoteCanvas) FocusLost() {
	rc.focused = false
	rc.modMu.Lock()
	for m := range rc.modsHeld {
		delete(rc.modsHeld, m)
	}
	rc.modMu.Unlock()
}

func modNameForKey(k fyne.KeyName) string {
	switch k {
	case desktop.KeyShiftLeft, desktop.KeyShiftRight:
		return "shift"
	case desktop.KeyControlLeft, desktop.KeyControlRight:
		return "ctrl"
	case desktop.KeyAltLeft, desktop.KeyAltRight:
		return "alt"
	case desktop.KeySuperLeft, desktop.KeySuperRight:
		return "super"
	}
	return ""
}

func (rc *remoteCanvas) activeMods() (list []string, hasNonShift bool) {
	rc.modMu.Lock()
	defer rc.modMu.Unlock()
	for m, on := range rc.modsHeld {
		if !on {
			continue
		}
		list = append(list, m)
		if m != "shift" {
			hasNonShift = true
		}
	}
	return list, hasNonShift
}

func isPrintableKey(k fyne.KeyName) bool {
	if len(k) == 1 {
		return true
	}
	switch k {
	case fyne.KeySpace, fyne.KeyComma, fyne.KeyPeriod, fyne.KeySlash, fyne.KeyBackslash,
		fyne.KeySemicolon, fyne.KeyApostrophe, fyne.KeyEqual, fyne.KeyMinus,
		fyne.KeyLeftBracket, fyne.KeyRightBracket, fyne.KeyBackTick:
		return true
	}
	return false
}

func (rc *remoteCanvas) KeyDown(e *fyne.KeyEvent) {
	if rc.onKey == nil || e == nil {
		return
	}
	if m := modNameForKey(e.Name); m != "" {
		rc.modMu.Lock()
		rc.modsHeld[m] = true
		rc.modMu.Unlock()
		mods, _ := rc.activeMods()
		rc.onKey("key_down", e.Name, mods)
		return
	}
	mods, hasNonShift := rc.activeMods()
	if hasNonShift || !isPrintableKey(e.Name) {
		rc.onKey("key_down", e.Name, mods)
	}
}

func (rc *remoteCanvas) KeyUp(e *fyne.KeyEvent) {
	if rc.onKey == nil || e == nil {
		return
	}
	if m := modNameForKey(e.Name); m != "" {
		rc.modMu.Lock()
		delete(rc.modsHeld, m)
		rc.modMu.Unlock()
		mods, _ := rc.activeMods()
		rc.onKey("key_up", e.Name, mods)
		return
	}
	mods, hasNonShift := rc.activeMods()
	if hasNonShift || !isPrintableKey(e.Name) {
		rc.onKey("key_up", e.Name, mods)
	}
}

func (rc *remoteCanvas) TypedRune(r rune) {
	_, hasNonShift := rc.activeMods()
	if hasNonShift {
		return
	}
	if rc.onRune != nil {
		rc.onRune(r)
	}
}
func (rc *remoteCanvas) TypedKey(e *fyne.KeyEvent) {
	// KeyDown/KeyUp already handles non-printable and modified keys when desktop.Keyable is active.
	if e == nil || rc.onKey == nil {
		return
	}
	if !isPrintableKey(e.Name) && modNameForKey(e.Name) == "" {
		return
	}
}

func (b *dashboard) screenView(d protocol.Device) sessionView {
	sv, _ := b.screenViewWithControl(d, nil, true)
	return sv
}

func (b *dashboard) screenViewWithControl(d protocol.Device, onSave func(string), showSysAudio bool) (sessionView, *mediaViewControl) {
	scope := newScope()
	rc := newRemoteCanvas()
	viewport := container.NewScroll(rc)
	var zoomed bool
	resizeView := func() {
		size := fyne.NewSize(1, 1)
		if zoomed && rc.img.Image != nil {
			b := rc.img.Image.Bounds()
			size = fyne.NewSize(float32(b.Dx()), float32(b.Dy()))
		}
		if rc.img.MinSize() != size {
			rc.img.SetMinSize(size)
			rc.Refresh()
			viewport.Refresh()
		}
	}
	zoom := widget.NewCheck("Actual size", func(on bool) {
		zoomed = on
		resizeView()
		if !on {
			viewport.ScrollToTop()
			viewport.Offset = fyne.Position{}
			viewport.Refresh()
		}
	})
	status := widget.NewLabel("Connecting to display…")

	var mu sync.Mutex
	var activeStream *client.Stream
	var displays []protocol.Display
	var lastMove time.Time
	controlEnabled := true
	syncClipboard := false
	lastClip := ""

	selectedDisplay := 0
	layoutVal := "single"
	fpsVal := 30
	qualityVal := 75
	scaleVal := 0.75
	compVal := "jpeg"
	userChangedFPS := false
	var latestImg image.Image

	type control struct {
		stream *client.Stream
		frame  protocol.ScreenFrame
	}
	sendCh := make(chan control, 128)
	ackCh := make(chan *client.Stream, 1)
	var pendingAckSeq atomic.Uint64
	go func() {
		for {
			// Prioritize interactive input/control frames ahead of cumulative frame ACKs.
			select {
			case <-scope.done:
				return
			case c := <-sendCh:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
				continue
			default:
			}
			select {
			case <-scope.done:
				return
			case c := <-sendCh:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
			case st := <-ackCh:
				seq := pendingAckSeq.Load()
				if seq > 0 && st != nil {
					if st.WriteJSONTimeout(protocol.ScreenFrame{Kind: "ack", Seq: seq}, 5*time.Second) != nil {
						st.Close()
					}
				}
			}
		}
	}()
	queueAck := func(st *client.Stream, seq uint64) {
		if seq == 0 || st == nil {
			return
		}
		pendingAckSeq.Store(seq)
		select {
		case ackCh <- st:
		default:
		}
	}
	send := func(f protocol.ScreenFrame) {
		mu.Lock()
		st := activeStream
		mu.Unlock()
		if st == nil {
			return
		}
		select {
		case sendCh <- control{st, f}:
		default:
			if f.Kind != "mouse" || f.Action != "move" {
				st.Close()
			}
		}
	}

	applyingPreset := false
	sendConfig := func() {
		if applyingPreset {
			return
		}
		rc.img.ScaleMode = canvas.ImageScaleFastest
		if compVal == "png" {
			rc.img.ScaleMode = canvas.ImageScaleSmooth
		}

		send(protocol.ScreenFrame{
			Kind: "config", MediaV2: true, Tiles: true,
			Display:       selectedDisplay,
			Layout:        layoutVal,
			FPS:           fpsVal,
			Quality:       qualityVal,
			Scale:         scaleVal,
			Compression:   compVal,
			SyncClipboard: syncClipboard,
		})
	}

	rc.onFocus = func() {
		// Force a fresh full keyframe on focus return to prevent stale GPU backbuffer flashes.
		sendConfig()
		rc.img.Refresh()
	}
	rc.onMouse = func(action string, x, y float64, button string) {
		if !controlEnabled {
			return
		}
		if action == "move" {
			now := time.Now()
			if now.Sub(lastMove) < 16*time.Millisecond {
				return
			}
			lastMove = now
		}
		send(protocol.ScreenFrame{Kind: "mouse", Display: selectedDisplay, Action: action, X: x, Y: y, Button: button})
	}
	rc.onScroll = func(x, y, dx, dy float64) {
		if !controlEnabled {
			return
		}
		send(protocol.ScreenFrame{Kind: "scroll", Display: selectedDisplay, X: x, Y: y, DeltaX: dx, DeltaY: dy})
	}
	rc.onRune = func(r rune) {
		if !controlEnabled {
			return
		}
		send(protocol.ScreenFrame{Kind: "key", Action: "char", Text: string(r)})
	}
	rc.onKey = func(action string, key fyne.KeyName, mods []string) {
		if !controlEnabled {
			return
		}
		send(protocol.ScreenFrame{Kind: "key", Action: action, Key: string(key), Modifiers: mods})
	}

	formatDisplayLabel := func(idx int, disp protocol.Display) string {
		name := strings.TrimSpace(disp.Name)
		if name == "" || strings.HasPrefix(name, `\\.\DISPLAY`) {
			name = fmt.Sprintf("Display %d", idx+1)
		}
		if disp.Primary {
			return fmt.Sprintf("%s · Primary (%dx%d)", name, disp.Width, disp.Height)
		}
		return fmt.Sprintf("%s (%dx%d)", name, disp.Width, disp.Height)
	}

	displaySelect := widget.NewSelect([]string{"Primary"}, func(val string) {
		for idx, disp := range displays {
			if formatDisplayLabel(idx, disp) == val {
				selectedDisplay = disp.ID
				layoutVal = "single"
				sendConfig()
				return
			}
		}
	})
	fpsSelect := widget.NewSelect([]string{"5 FPS", "8 FPS", "10 FPS", "12 FPS", "15 FPS", "24 FPS", "30 FPS", "60 FPS"}, func(val string) {
		if n, err := strconv.Atoi(strings.TrimSuffix(val, " FPS")); err == nil {
			if !applyingPreset {
				userChangedFPS = true
			}
			fpsVal = n
			sendConfig()
		}
	})
	applyingPreset = true
	fpsSelect.SetSelected("30 FPS")
	applyingPreset = false

	qualSelect := widget.NewSelect([]string{"Quality: 40%", "Quality: 45%", "Quality: 60%", "Quality: 75%", "Quality: 85%", "Quality: 90%", "Quality: 100%"}, func(val string) {
		trimmed := strings.TrimSuffix(strings.TrimPrefix(val, "Quality: "), "%")
		if n, err := strconv.Atoi(trimmed); err == nil {
			qualityVal = n
			sendConfig()
		}
	})
	qualSelect.SetSelected("Quality: 75%")

	scaleSelect := widget.NewSelect([]string{"Scale: 50%", "Scale: 75%", "Scale: 100%"}, func(val string) {
		trimmed := strings.TrimSuffix(strings.TrimPrefix(val, "Scale: "), "%")
		if n, err := strconv.Atoi(trimmed); err == nil {
			scaleVal = float64(n) / 100.0
			sendConfig()
		}
	})
	scaleSelect.SetSelected("Scale: 75%")

	compSelect := widget.NewSelect([]string{"JPEG", "PNG"}, func(val string) {
		compVal = strings.ToLower(val)
		if compVal == "png" {
			qualSelect.Disable()
		} else {
			qualSelect.Enable()
		}
		sendConfig()
	})
	compSelect.SetSelected("JPEG")

	layoutSelect := widget.NewSelect([]string{"Single display", "Side-by-side (All)", "Stacked (All)", "Grid (All)"}, func(val string) {
		switch val {
		case "Side-by-side (All)":
			layoutVal = "side_by_side"
			displaySelect.Disable()
		case "Stacked (All)":
			layoutVal = "stacked"
			displaySelect.Disable()
		case "Grid (All)":
			layoutVal = "grid"
			displaySelect.Disable()
		default:
			layoutVal = "single"
			displaySelect.Enable()
		}
		sendConfig()
	})
	layoutSelect.SetSelected("Single display")
	layoutSelect.Hide() // shown only when the device reports multiple displays

	presetSelect := widget.NewSelect([]string{"Balanced", "Ultra 60 FPS", "Crisp 60 FPS", "High quality", "Low bandwidth", "Maximum quality (PNG)"}, func(val string) {
		userChangedFPS = true
		switch val {
		case "Ultra 60 FPS":
			fpsVal, qualityVal, scaleVal, compVal = 60, 86, 1.0, "jpeg"
		case "Crisp 60 FPS":
			fpsVal, qualityVal, scaleVal, compVal = 60, 96, 1.0, "jpeg"
		case "Low bandwidth":
			fpsVal, qualityVal, scaleVal, compVal = 10, 50, 0.5, "jpeg"
		case "High quality":
			fpsVal, qualityVal, scaleVal, compVal = 60, 90, 1.0, "jpeg"
		case "Maximum quality (PNG)":
			fpsVal, qualityVal, scaleVal, compVal = 30, 100, 1.0, "png"
		default:
			fpsVal, qualityVal, scaleVal, compVal = 30, 82, 0.85, "jpeg"
		}
		applyingPreset = true
		fpsSelect.SetSelected(fmt.Sprintf("%d FPS", fpsVal))
		qualSelect.SetSelected(fmt.Sprintf("Quality: %d%%", qualityVal))
		scaleSelect.SetSelected(fmt.Sprintf("Scale: %.0f%%", scaleVal*100))
		compSelect.SetSelected(strings.ToUpper(compVal))
		applyingPreset = false
		sendConfig()
	})
	applyingPreset = true
	presetSelect.SetSelected("Balanced")
	applyingPreset = false
	userChangedFPS = false

	refreshDisps := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		send(protocol.ScreenFrame{Kind: "displays"})
	})

	ctrlCheck := widget.NewCheck("Control", func(v bool) { controlEnabled = v })
	ctrlCheck.SetChecked(true)

	clipCheck := widget.NewCheck("Clipboard Sync", func(v bool) { syncClipboard = v; sendConfig() })
	clipCheck.SetChecked(false)

	sendClipBtn := widget.NewButtonWithIcon("Paste", theme.ContentPasteIcon(), func() {
		txt := fyne.CurrentApp().Clipboard().Content()
		if txt != "" {
			lastClip = txt
			send(protocol.ScreenFrame{Kind: "clipboard", Clipboard: txt})
		}
	})

	rec := newVideoSegmentRecorder(d.Host, "screen", 15)
	var autoRecord atomic.Bool
	var recBtn *widget.Button
	notifySave := func(msg string) {
		scope.update(func() { status.SetText(msg) })
		if onSave != nil {
			onSave(msg)
		}
	}
	updateRecBtn := func(active bool) {
		scope.update(func() {
			if recBtn == nil {
				return
			}
			if active {
				recBtn.SetText("Stop Rec")
				recBtn.SetIcon(theme.MediaStopIcon())
				recBtn.Importance = widget.DangerImportance
			} else {
				recBtn.SetText("Record")
				recBtn.SetIcon(theme.MediaRecordIcon())
				recBtn.Importance = widget.MediumImportance
			}
		})
	}
	stopRec := func() {
		if !rec.Active() {
			return
		}
		path := rec.Stop()
		updateRecBtn(false)
		if path != "" {
			notifySave("Saved screen recording: " + filepath.Base(path))
		}
	}
	startRec := func() {
		if rec.Active() {
			return
		}
		rec.Start(min(fpsVal, 30))
		updateRecBtn(true)
		notifySave("Recording screen to " + recordingsDirDisplay(d.Host))
	}
	scope.add(stopRec)

	takeSnapshot := func() (string, error) {
		mu.Lock()
		im := latestImg
		mu.Unlock()
		path, err := saveSnapshotImage(d.Host, "screen", im)
		if err != nil {
			notifySave("Snapshot failed: " + err.Error())
			return "", err
		}
		notifySave("Saved screenshot: " + filepath.Base(path))
		return path, nil
	}

	shotBtn := widget.NewButtonWithIcon("Screenshot", theme.DocumentSaveIcon(), func() {
		_, _ = takeSnapshot()
	})

	recBtn = widget.NewButtonWithIcon("Record", theme.MediaRecordIcon(), func() {
		if rec.Active() {
			stopRec()
		} else {
			startRec()
		}
	})

	folderBtn := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		openRecordingsFolder(recordingsDirDisplay(d.Host))
	})

	screenBody := container.NewStack(viewport)
	var shortcutsBtn *widget.Button
	shortcutsBtn = widget.NewButton("Keys", func() {
		items := []*fyne.MenuItem{
			fyne.NewMenuItem("Win / Super Key", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(desktop.KeySuperLeft)})
			}),
			fyne.NewMenuItem("Win + R (Run)", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "R", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Win + E (Explorer)", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "E", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Win + D (Desktop)", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "D", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Alt + Tab", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(fyne.KeyTab), Modifiers: []string{"alt"}})
			}),
			fyne.NewMenuItem("Ctrl + Shift + Esc (Task Mgr)", func() {
				send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(fyne.KeyEscape), Modifiers: []string{"ctrl", "shift"}})
			}),
		}
		c := fyne.CurrentApp().Driver().CanvasForObject(shortcutsBtn)
		if c == nil {
			c = b.Canvas()
		}
		m := widget.NewPopUpMenu(fyne.NewMenu("", items...), c)
		m.ShowAtPosition(fyne.CurrentApp().Driver().AbsolutePositionForObject(shortcutsBtn).Add(fyne.NewPos(0, shortcutsBtn.Size().Height)))
	})

	var fullActive bool
	var exitFullscreen func()
	var fullBtn *widget.Button
	fullBtn = widget.NewButtonWithIcon("Fullscreen", theme.ViewFullScreenIcon(), func() {
		if fullActive && exitFullscreen != nil {
			exitFullscreen()
			return
		}
		// Fullscreen the SAME window so it always enters fullscreen on the exact monitor
		// where the user clicked Fullscreen (never jumping to another monitor or spanning screens).
		fw := windowForObject(fullBtn, b.Window)
		if fw == nil {
			return
		}
		fullActive = true
		prevContent := fw.Content()
		prevKeyHandler := fw.Canvas().OnTypedKey()

		screenBody.Objects = nil
		screenBody.Refresh()

		winKeyBtn := widget.NewButton("Win", func() {
			send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(desktop.KeySuperLeft)})
			fw.Canvas().Focus(rc)
		})
		winKeyBtn.Importance = widget.LowImportance
		exitBtn := widget.NewButtonWithIcon("Exit (Esc)", theme.ViewRestoreIcon(), func() {
			if exitFullscreen != nil {
				exitFullscreen()
			}
		})
		exitBtn.Importance = widget.HighImportance

		overlayBar := container.NewHBox(layout.NewSpacer(), winKeyBtn, exitBtn)
		overlay := container.NewVBox(
			overlayBar,
			layout.NewSpacer(),
		)
		var hideTimer *time.Timer
		var hideMu sync.Mutex
		scheduleHide := func() {
			hideMu.Lock()
			if hideTimer != nil {
				hideTimer.Stop()
			}
			hideTimer = time.AfterFunc(2500*time.Millisecond, func() {
				fyne.Do(func() {
					if fullActive {
						overlayBar.Hide()
					}
				})
			})
			hideMu.Unlock()
		}
		rc.onTopEdge = func(nearTop bool) {
			if nearTop {
				hideMu.Lock()
				if hideTimer != nil {
					hideTimer.Stop()
					hideTimer = nil
				}
				hideMu.Unlock()
				if overlayBar.Hidden {
					overlayBar.Show()
				}
			} else if !overlayBar.Hidden {
				scheduleHide()
			}
		}

		exitFullscreen = func() {
			if !fullActive {
				return
			}
			fullActive = false
			exitFullscreen = nil
			rc.onTopEdge = nil
			hideMu.Lock()
			if hideTimer != nil {
				hideTimer.Stop()
				hideTimer = nil
			}
			hideMu.Unlock()
			fw.SetFullScreen(false)
			fw.SetPadded(true)
			fw.Canvas().SetOnTypedKey(prevKeyHandler)
			screenBody.Objects = []fyne.CanvasObject{viewport}
			screenBody.Refresh()
			fw.SetContent(prevContent)
			viewport.Offset = fyne.Position{}
			viewport.Refresh()
			rc.Refresh()
			resizeView()
			fw.Canvas().Focus(rc)
		}
		scheduleHide()

		fw.SetPadded(false)
		fw.SetContent(container.NewStack(viewport, overlay))
		fw.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
			if ev.Name == fyne.KeyEscape && exitFullscreen != nil {
				exitFullscreen()
				return
			}
			if prevKeyHandler != nil {
				prevKeyHandler(ev)
			}
		})
		fw.SetFullScreen(true)
		viewport.Refresh()
		rc.Refresh()
		fw.Canvas().Focus(rc)
	})
	scope.add(func() {
		if fullActive && exitFullscreen != nil {
			fyne.Do(func() {
				if exitFullscreen != nil {
					exitFullscreen()
				}
			})
		}
	})

	var sysAudioCheck *widget.Check
	if showSysAudio && b.available(d, "audio") {
		var sysAudioMu sync.Mutex
		var sysAudioStream *client.Stream
		var sysAudioPlayer *audioPlayer
		sysAudioOn := false
		stopSysAudio := func() {
			sysAudioMu.Lock()
			sysAudioOn = false
			st := sysAudioStream
			sysAudioStream = nil
			p := sysAudioPlayer
			sysAudioPlayer = nil
			sysAudioMu.Unlock()
			if st != nil {
				_ = st.Close()
			}
			if p != nil {
				p.Close()
			}
		}
		scope.add(stopSysAudio)

		sysAudioCheck = widget.NewCheck("Audio", func(on bool) {
			if !on {
				stopSysAudio()
				return
			}
			enableAudioPlayback()
			sysAudioMu.Lock()
			if sysAudioOn {
				sysAudioMu.Unlock()
				return
			}
			sysAudioOn = true
			sysAudioMu.Unlock()
			go func() {
				const rate = 24000
				const latency = 80
				st, err := b.api.OpenSession(d.ID, "audio")
				if err != nil {
					scope.update(func() {
						status.SetText("System audio error: " + err.Error())
						sysAudioCheck.SetChecked(false)
					})
					stopSysAudio()
					return
				}
				sysAudioMu.Lock()
				if !sysAudioOn {
					sysAudioMu.Unlock()
					_ = st.Close()
					return
				}
				sysAudioStream = st
				sysAudioPlayer = newAudioPlayer(rate)
				sysAudioMu.Unlock()
				defer stopSysAudio()

				_ = st.WriteJSON(protocol.AudioStreamFrame{
					Kind:       "start",
					Source:     protocol.AudioSourceOutput,
					Device:     "all",
					SampleRate: rate,
					LatencyMs:  latency,
					Binary:     true,
				})
				for !scope.closed() {
					var f protocol.AudioStreamFrame
					af, isBin, err := st.ReadAudioOrJSON(&f)
					if err != nil {
						return
					}
					var pcm []byte
					if isBin {
						pcm = af.Data
					} else if f.Kind == "audio" {
						pcm = f.Data
					} else if f.Kind == "error" && f.Error != "" {
						msg := f.Error
						scope.update(func() {
							status.SetText("System audio: " + msg)
							sysAudioCheck.SetChecked(false)
						})
						return
					}
					if len(pcm) > 0 {
						sysAudioMu.Lock()
						p := sysAudioPlayer
						sysAudioMu.Unlock()
						if p != nil {
							p.Write(pcm)
						}
					}
				}
			}()
		})
	}

	toolbarItems := []fyne.CanvasObject{
		displaySelect,
		refreshDisps,
		layoutSelect,
		presetSelect,
		zoom,
		fpsSelect,
		qualSelect,
		scaleSelect,
		compSelect,
		ctrlCheck,
		clipCheck,
	}
	if sysAudioCheck != nil {
		toolbarItems = append(toolbarItems, sysAudioCheck)
	}
	toolbarItems = append(toolbarItems,
		sendClipBtn,
		shortcutsBtn,
		shotBtn,
		recBtn,
		folderBtn,
		fullBtn,
	)
	toolbar := container.NewHBox(toolbarItems...)

	// Automatic reconnect loop until tab scope is closed.
	go func() {
		reconnects := 0
		for !scope.closed() {
			stream, err := b.api.OpenSession(d.ID, "screen")
			if err != nil {
				scope.update(func() { status.SetText("Reconnecting… (" + err.Error() + ")") })
				select {
				case <-scope.done:
					return
				case <-time.After(2 * time.Second):
					continue
				}
			}
			mu.Lock()
			activeStream = stream
			mu.Unlock()
			releasePriority := client.InteractiveStream()
			unregister := scope.add(func() { stream.Close() })
			routeLabel := stream.RouteLabel()
			isDirect := stream.IsDirect()
			pendingAckSeq.Store(0)
			scope.update(func() {
				if isDirect && !userChangedFPS && fpsVal < 60 {
					applyingPreset = true
					fpsVal = 60
					fpsSelect.SetSelected("60 FPS")
					applyingPreset = false
				}
				status.SetText("Connected, " + routeLabel + ", " + d.Host)
				sendConfig()
			})

			unavailable := false
			v := &videoPreview{scope: scope, since: time.Now(), reconnects: reconnects, route: routeLabel, show: func(im image.Image, msg string) {
				if im != nil {
					mu.Lock()
					latestImg = im
					mu.Unlock()
					if autoRecord.Load() && !rec.Active() {
						startRec()
					}
					if rec.Active() {
						rec.WriteImage(im)
					}
					rc.setImage(im)
					resizeView()
				} else {
					status.SetText(msg)
				}
			}}
			for !scope.closed() {
				var f protocol.ScreenFrame
				mf, isMedia, err := stream.ReadMediaOrJSON(&f)
				if err != nil {
					break
				}
				if !isMedia && f.Kind == "frame" {
					mf = client.MediaFrame{Format: f.Format, Width: f.Width, Height: f.Height, Seq: f.Seq, Data: f.Data}
					isMedia = true
				}
				if isMedia {
					if err := v.submit(mf); err != nil {
						break
					}
					queueAck(stream, mf.Seq)
					continue
				}
				switch f.Kind {
				case "displays":
					scope.update(func() {
						displays = f.Displays
						if len(displays) > 1 {
							layoutSelect.Show()
						} else {
							layoutSelect.Hide()
							layoutVal = "single"
							displaySelect.Enable()
						}
						selectedDisplay = f.Display
						opts := make([]string, 0, len(displays))
						cur := ""
						for idx, disp := range displays {
							label := formatDisplayLabel(idx, disp)
							opts = append(opts, label)
							if disp.ID == selectedDisplay {
								cur = label
							}
						}

						displaySelect.Options = opts
						if cur != "" {
							displaySelect.SetSelected(cur)
						} else if len(opts) > 0 {
							displaySelect.SetSelected(opts[0])
						}
					})
				case "clipboard":
					scope.update(func() {
						if syncClipboard && f.Clipboard != "" && f.Clipboard != lastClip {
							lastClip = f.Clipboard
							fyne.CurrentApp().Clipboard().SetContent(f.Clipboard)
						}
					})
				case "error":
					scope.update(func() { status.SetText("Screen error: " + f.Error) })
					unavailable = f.Unavailable
				}
				if unavailable {
					break
				}
			}
			releasePriority()
			unregister()
			stream.Close()
			mu.Lock()
			if activeStream == stream {
				activeStream = nil
			}
			mu.Unlock()
			if unavailable {
				return
			}
			if !scope.closed() {
				transport.Global.RecordReconnect()
				reconnects++
				scope.update(func() { status.SetText("Disconnected. Reconnecting…") })
				select {
				case <-scope.done:
					return
				case <-time.After(2 * time.Second):
				}
			}
		}
	}()

	footer := container.NewHScroll(status)
	content := container.NewBorder(container.NewHScroll(toolbar), footer, nil, nil, screenBody)
	ctrl := &mediaViewControl{
		setAutoRecord: func(on bool) {
			autoRecord.Store(on)
			if on {
				startRec()
			} else {
				stopRec()
			}
		},
		snapshot:    takeSnapshot,
		isRecording: rec.Active,
	}
	return sessionView{scope: scope, content: content}, ctrl
}
