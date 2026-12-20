package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

type castSource struct {
	ID    string
	Label string
}

type castTarget struct {
	deviceID int64
	stream   *client.Stream
	busy     atomic.Bool
	sendMu   sync.Mutex
}

type screenCastSession struct {
	mu        sync.Mutex
	api       *client.Client
	active    atomic.Bool
	paused    atomic.Bool
	qual      atomic.Int32
	maxWidth  atomic.Int32
	stopCh    chan struct{}
	targets   []*castTarget
	mode      string
	fps       int
	sourceID  string
	status    string
	onStatus  func(string)
	onBarSync func()
}

func (s *screenCastSession) notifyBar() {
	s.mu.Lock()
	cb := s.onBarSync
	s.mu.Unlock()
	if cb != nil {
		fyne.Do(cb)
	}
}

func (s *screenCastSession) togglePause() bool {
	if !s.active.Load() {
		return false
	}
	nowPaused := !s.paused.Load()
	s.paused.Store(nowPaused)
	s.notifyBar()
	return nowPaused
}

func (s *screenCastSession) stop() {
	s.mu.Lock()
	if !s.active.Swap(false) {
		s.mu.Unlock()
		return
	}
	s.paused.Store(false)
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	tgs := s.targets
	s.targets = nil
	api := s.api
	cb := s.onStatus
	barCB := s.onBarSync
	s.status = "Screen cast stopped."
	s.mu.Unlock()

	if barCB != nil {
		fyne.Do(barCB)
	}
	if cb != nil {
		fyne.Do(func() { cb("Stopping screen cast…") })
	}

	go func() {
		var wg sync.WaitGroup
		for _, tgt := range tgs {
			t := tgt
			wg.Add(1)
			go func() {
				defer wg.Done()
				t.sendMu.Lock()
				_ = t.stream.SetWriteDeadline(time.Now().Add(2 * time.Second))
				err := t.stream.WriteJSON(protocol.SysMgmtFrame{ID: protocol.NewID(), Op: "demo.stop"})
				if err == nil {
					_ = t.stream.SetReadDeadline(time.Now().Add(2 * time.Second))
					var ack protocol.SysMgmtFrame
					_ = t.stream.ReadJSON(&ack)
				}
				_ = t.stream.Close()
				t.sendMu.Unlock()
				if err != nil && api != nil && t.deviceID > 0 {
					if fs, e := api.OpenSession(t.deviceID, "sysmgmt"); e == nil {
						_ = fs.SetWriteDeadline(time.Now().Add(2 * time.Second))
						_ = fs.WriteJSON(protocol.SysMgmtFrame{ID: protocol.NewID(), Op: "demo.stop"})
						_ = fs.SetReadDeadline(time.Now().Add(2 * time.Second))
						var ack protocol.SysMgmtFrame
						_ = fs.ReadJSON(&ack)
						_ = fs.Close()
					}
				}
			}()
		}
		wg.Wait()
		if cb != nil {
			fyne.Do(func() { cb("Screen cast stopped.") })
		}
		if barCB != nil {
			fyne.Do(barCB)
		}
	}()
}

func (b *dashboard) buildCastBar() *fyne.Container {
	if b.activeCast == nil {
		b.activeCast = &screenCastSession{}
	}
	sess := b.activeCast
	lbl := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	var pauseBtn, manageBtn, stopBtn *widget.Button
	bar := container.NewHBox()

	syncBar := func() {
		if !sess.active.Load() {
			bar.Hide()
			return
		}
		sess.mu.Lock()
		n := len(sess.targets)
		mode := sess.mode
		fps := sess.fps
		sess.mu.Unlock()
		if sess.paused.Load() {
			lbl.SetText(fmt.Sprintf("Screen Cast PAUSED (%s, %d FPS) · %d device(s)", mode, fps, n))
			pauseBtn.SetText("Resume")
			pauseBtn.SetIcon(theme.MediaPlayIcon())
		} else {
			lbl.SetText(fmt.Sprintf("Casting Screen (%s, %d FPS) · %d device(s)", mode, fps, n))
			pauseBtn.SetText("Pause")
			pauseBtn.SetIcon(theme.MediaPauseIcon())
		}
		bar.Show()
	}

	pauseBtn = widget.NewButtonWithIcon("Pause", theme.MediaPauseIcon(), func() {
		sess.togglePause()
	})
	manageBtn = widget.NewButtonWithIcon("Manage…", theme.SettingsIcon(), func() {
		b.openDemoCastDialog(b.Window, nil)
	})
	stopBtn = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), func() {
		sess.stop()
	})
	stopBtn.Importance = widget.DangerImportance

	bar.Objects = []fyne.CanvasObject{lbl, layout.NewSpacer(), pauseBtn, manageBtn, stopBtn}
	bar.Hide()

	sess.mu.Lock()
	sess.api = &b.api
	sess.onBarSync = syncBar
	sess.mu.Unlock()
	return bar
}

// buildTargetPicker constructs a reusable device / group / all-online target selector.
func (b *dashboard) buildTargetPicker(initial []protocol.Device, onlineOnly bool) (fyne.CanvasObject, func() []protocol.Device) {
	groupNames := make([]string, 0, len(b.data.Groups))
	for _, g := range b.data.Groups {
		groupNames = append(groupNames, g.Name)
	}
	selectedIDs := map[int64]bool{}
	for _, d := range initial {
		selectedIDs[d.ID] = true
	}

	targetSummary := widget.NewLabel("")
	targetSummary.Wrapping = fyne.TextWrapWord

	modeOptions := []string{"Pick Specific Devices", "By Device Group", "All Online Devices"}
	defaultMode := "Pick Specific Devices"
	if len(initial) == 0 && len(groupNames) > 0 {
		defaultMode = "By Device Group"
	}

	var modeSelect *widget.Select
	var groupSelect *widget.Select
	deviceChecksBox := container.NewVBox()
	deviceScroll := container.NewVScroll(deviceChecksBox)
	deviceScroll.SetMinSize(fyne.NewSize(260, 125))

	resolveTargets := func() []protocol.Device {
		if modeSelect == nil {
			return initial
		}
		var out []protocol.Device
		for _, d := range b.data.Devices {
			if onlineOnly && !d.Online {
				continue
			}
			switch modeSelect.Selected {
			case "By Device Group":
				if groupSelect != nil && d.Group == groupSelect.Selected {
					out = append(out, d)
				}
			case "All Online Devices":
				if d.Online {
					out = append(out, d)
				}
			default:
				if selectedIDs[d.ID] {
					out = append(out, d)
				}
			}
		}
		return out
	}

	updateSummary := func() {
		t := resolveTargets()
		online := 0
		for _, d := range t {
			if d.Online {
				online++
			}
		}
		targetSummary.SetText(fmt.Sprintf("Targeting %d device(s) (%d online)", len(t), online))
	}

	for _, dev := range b.data.Devices {
		d := dev
		state := "offline"
		if d.Online {
			state = "online"
		}
		chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s · %s)", d.Host, d.Group, platform(d.OS), state), func(on bool) {
			if on {
				selectedIDs[d.ID] = true
			} else {
				delete(selectedIDs, d.ID)
			}
			updateSummary()
		})
		chk.Checked = selectedIDs[d.ID]
		deviceChecksBox.Add(chk)
	}

	groupSelect = widget.NewSelect(groupNames, func(string) { updateSummary() })
	if len(groupNames) > 0 {
		groupSelect.SetSelected(groupNames[0])
	}
	modeSelect = widget.NewSelect(modeOptions, func(sel string) {
		switch sel {
		case "By Device Group":
			groupSelect.Show()
			deviceScroll.Hide()
		case "All Online Devices":
			groupSelect.Hide()
			deviceScroll.Hide()
		default:
			groupSelect.Hide()
			deviceScroll.Show()
		}
		updateSummary()
	})
	modeSelect.SetSelected(defaultMode)
	updateSummary()

	ui := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Target Scope", modeSelect),
			widget.NewFormItem("Device Group", groupSelect),
		),
		deviceScroll,
		targetSummary,
	)
	return ui, resolveTargets
}

func (b *dashboard) openDemoCastDialog(parent fyne.Window, initial []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	if b.activeCast == nil {
		b.activeCast = &screenCastSession{}
	}
	sess := b.activeCast

	pickerUI, resolveTargets := b.buildTargetPicker(initial, true)

	statusLbl := widget.NewLabel("Ready to cast your screen. Casting continues in background when closed.")
	statusLbl.Wrapping = fyne.TextWrapWord

	castModeSel := widget.NewRadioGroup([]string{
		"Fullscreen (Locked — disables local mouse & keyboard)",
		"Windowed (Unlocked — viewers can watch in a window)",
	}, nil)
	castModeSel.SetSelected("Fullscreen (Locked — disables local mouse & keyboard)")

	fpsSel := widget.NewSelect([]string{"10 FPS", "15 FPS", "30 FPS", "60 FPS"}, nil)
	fpsSel.SetSelected("30 FPS")

	qualSel := widget.NewSelect([]string{"Low (45%)", "Balanced (65%)", "High (82%)", "Ultra (92%)", "Crisp (98%)"}, nil)
	qualSel.SetSelected("High (82%)")

	resSel := widget.NewSelect([]string{"Auto (1920px)", "QHD (2560px)", "Native (Full Res)", "HD (1280px)", "Compact (960px)"}, nil)
	resSel.SetSelected("Auto (1920px)")

	parseQual := func(s string) int {
		switch s {
		case "Low (45%)":
			return 45
		case "Balanced (65%)":
			return 65
		case "Ultra (92%)":
			return 92
		case "Crisp (98%)":
			return 98
		default:
			return 82
		}
	}
	parseMaxWidth := func(s string) int {
		switch s {
		case "QHD (2560px)":
			return 2560
		case "Native (Full Res)":
			return 0
		case "HD (1280px)":
			return 1280
		case "Compact (960px)":
			return 960
		default:
			return 1920
		}
	}

	sources := listLocalCastSources()
	sourceLabels := make([]string, len(sources))
	for i, s := range sources {
		sourceLabels[i] = s.Label
	}
	sourceSel := widget.NewSelect(sourceLabels, nil)
	if len(sourceLabels) > 0 {
		sourceSel.SetSelected(sourceLabels[0])
	}
	selectedSourceID := func() string {
		for _, s := range sources {
			if s.Label == sourceSel.Selected {
				return s.ID
			}
		}
		return "display:0"
	}
	refreshSourcesBtn := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		sources = listLocalCastSources()
		labels := make([]string, len(sources))
		for i, s := range sources {
			labels[i] = s.Label
		}
		sourceSel.Options = labels
		if len(labels) > 0 {
			sourceSel.SetSelected(labels[0])
		}
		sourceSel.Refresh()
	})

	qualSel.OnChanged = func(s string) {
		sess.qual.Store(int32(parseQual(s)))
	}
	resSel.OnChanged = func(s string) {
		sess.maxWidth.Store(int32(parseMaxWidth(s)))
	}
	sourceSel.OnChanged = func(string) {
		sess.mu.Lock()
		sess.sourceID = selectedSourceID()
		sess.mu.Unlock()
	}

	permRow := container.NewHBox()
	if !hasLocalScreenCapturePermission() {
		permLbl := widget.NewLabel("Screen Recording permission not granted for this build (only Noduno Admin will be visible).")
		permLbl.Wrapping = fyne.TextWrapWord
		permBtn := widget.NewButton("Open Settings", func() {
			if !requestLocalScreenCapturePermission() {
				openLocalScreenRecordingSettings()
			}
		})
		resetBtn := widget.NewButton("Reset TCC", func() {
			resetLocalScreenRecordingPermission()
		})
		permRow = container.NewBorder(nil, nil, nil, container.NewHBox(resetBtn, permBtn), permLbl)
	}

	var startBtn, stopBtn *widget.Button

	syncButtons := func() {
		if sess.active.Load() {
			startBtn.Disable()
			stopBtn.Enable()
			sess.mu.Lock()
			st := sess.status
			sess.mu.Unlock()
			if st != "" {
				statusLbl.SetText(st)
			}
		} else {
			startBtn.Enable()
			stopBtn.Disable()
		}
	}

	sess.mu.Lock()
	sess.api = &b.api
	sess.onStatus = func(s string) {
		statusLbl.SetText(s)
		syncButtons()
	}
	sess.mu.Unlock()

	startBtn = widget.NewButtonWithIcon("Start Casting", theme.MediaPlayIcon(), func() {
		if sess.active.Load() {
			return
		}
		targets := resolveTargets()
		if len(targets) == 0 {
			dialog.ShowInformation("No Online Targets", "Select at least one online device or group.", parent)
			return
		}
		mode := "window"
		if castModeSel.Selected == "Fullscreen (Locked — disables local mouse & keyboard)" {
			mode = "fullscreen"
		}
		fps := 30
		switch fpsSel.Selected {
		case "10 FPS":
			fps = 10
		case "15 FPS":
			fps = 15
		case "60 FPS":
			fps = 60
		}
		qual := parseQual(qualSel.Selected)
		maxW := parseMaxWidth(resSel.Selected)
		srcID := selectedSourceID()

		if _, err := captureLocalSourceJPEG(srcID, qual, maxW); err != nil {
			dialog.ShowError(err, parent)
			return
		}

		sess.active.Store(true)
		sess.qual.Store(int32(qual))
		sess.maxWidth.Store(int32(maxW))
		ch := make(chan struct{})
		sess.mu.Lock()
		sess.stopCh = ch
		sess.mode = mode
		sess.fps = fps
		sess.sourceID = srcID
		sess.status = fmt.Sprintf("Connecting to %d device(s)…", len(targets))
		sess.mu.Unlock()
		syncButtons()
		if b.status != nil {
			b.status.SetText(fmt.Sprintf("Screen Cast starting (%s, %d FPS)…", mode, fps))
		}

		go func() {
			var opened []*castTarget
			var mu sync.Mutex
			var wg sync.WaitGroup
			for _, dev := range targets {
				d := dev
				wg.Add(1)
				go func() {
					defer wg.Done()
					st, err := b.api.OpenSession(d.ID, "sysmgmt")
					if err != nil {
						return
					}
					if err := st.WriteJSON(protocol.SysMgmtFrame{
						ID:   protocol.NewID(),
						Op:   "demo.start",
						Demo: &protocol.DemoConfig{Mode: mode, Title: "Remote"},
					}); err != nil {
						st.Close()
						return
					}
					var resp protocol.SysMgmtFrame
					_ = st.SetReadDeadline(time.Now().Add(8 * time.Second))
					if err := st.ReadJSON(&resp); err != nil || (!resp.OK && resp.Error != "") {
						st.Close()
						return
					}
					_ = st.SetReadDeadline(time.Time{})
					mu.Lock()
					opened = append(opened, &castTarget{deviceID: d.ID, stream: st})
					mu.Unlock()
				}()
			}
			wg.Wait()

			if len(opened) == 0 {
				sess.active.Store(false)
				fyne.Do(func() {
					statusLbl.SetText("Failed to open Remote screen viewer on any target device.")
					syncButtons()
				})
				return
			}

			sess.mu.Lock()
			sess.targets = opened
			sess.status = fmt.Sprintf("Casting %s (%d FPS) to %d device(s) in background", mode, fps, len(opened))
			sess.mu.Unlock()
			sess.notifyBar()
			fyne.Do(func() {
				syncButtons()
				if b.status != nil {
					b.status.SetText(fmt.Sprintf("Casting Screen (%s, %d FPS) to %d device(s)", mode, fps, len(opened)))
				}
			})

			ticker := time.NewTicker(time.Second / time.Duration(fps))
			defer ticker.Stop()

			var frameCount atomic.Int64
			consecFail := 0
			for {
				select {
				case <-ch:
					return
				case <-ticker.C:
					if sess.paused.Load() {
						continue
					}
					curQual := int(sess.qual.Load())
					if curQual <= 0 {
						curQual = 82
					}
					curMaxW := int(sess.maxWidth.Load())
					sess.mu.Lock()
					curSrc := sess.sourceID
					sess.mu.Unlock()
					if curSrc == "" {
						curSrc = srcID
					}
					jpegBytes, err := captureLocalSourceJPEG(curSrc, curQual, curMaxW)
					if err != nil || len(jpegBytes) == 0 {
						consecFail++
						if consecFail >= 3 {
							errMsg := "Screen capture failed"
							if err != nil {
								errMsg = err.Error()
							}
							sess.stop()
							fyne.Do(func() {
								if b.status != nil {
									b.status.SetText(errMsg)
								}
							})
							return
						}
						continue
					}
					consecFail = 0
					n := frameCount.Add(1)
					// Zero-Base64 binary NDP2 media frame (relayed directly without JSON/Base64 overhead).
					mf := client.MediaFrame{
						Format: "jpeg",
						Width:  1920,
						Height: 1080,
						Seq:    uint64(n),
						Data:   jpegBytes,
					}
					for _, tgt := range opened {
						t := tgt
						if !t.busy.CompareAndSwap(false, true) {
							continue
						}
						go func() {
							defer t.busy.Store(false)
							t.sendMu.Lock()
							defer t.sendMu.Unlock()
							_ = t.stream.SetWriteDeadline(time.Now().Add(800 * time.Millisecond))
							_ = t.stream.WriteMediaFrame(mf)
						}()
					}
					if n%int64(fps) == 0 {
						msg := fmt.Sprintf("Casting %s (%d FPS, %d KB/frame) to %d device(s)", mode, fps, len(jpegBytes)/1024, len(opened))
						sess.mu.Lock()
						sess.status = msg
						cb := sess.onStatus
						sess.mu.Unlock()
						if cb != nil {
							fyne.Do(func() { cb(msg) })
						}
					}
				}
			}
		}()
	})
	startBtn.Importance = widget.HighImportance

	stopBtn = widget.NewButtonWithIcon("Stop Casting", theme.MediaStopIcon(), func() {
		sess.stop()
		if b.status != nil {
			b.status.SetText("Screen Cast stopped")
		}
	})
	pauseDlgBtn := widget.NewButtonWithIcon("Pause", theme.MediaPauseIcon(), func() {
		if sess.togglePause() {
			statusLbl.SetText("Screen cast paused.")
		}
	})
	syncPauseDlg := func() {
		if !sess.active.Load() {
			pauseDlgBtn.Disable()
			pauseDlgBtn.SetText("Pause")
			pauseDlgBtn.SetIcon(theme.MediaPauseIcon())
			return
		}
		pauseDlgBtn.Enable()
		if sess.paused.Load() {
			pauseDlgBtn.SetText("Resume")
			pauseDlgBtn.SetIcon(theme.MediaPlayIcon())
		} else {
			pauseDlgBtn.SetText("Pause")
			pauseDlgBtn.SetIcon(theme.MediaPauseIcon())
		}
	}
	origSync := syncButtons
	syncButtons = func() {
		origSync()
		syncPauseDlg()
	}
	syncButtons()

	content := container.NewVBox(
		permRow,
		pickerUI,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Display Mode", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		castModeSel,
		container.NewBorder(nil, nil, widget.NewLabel("Cast Source:"), refreshSourcesBtn, sourceSel),
		container.NewGridWithColumns(3,
			container.NewBorder(nil, nil, widget.NewLabel("FPS:"), nil, fpsSel),
			container.NewBorder(nil, nil, widget.NewLabel("Quality:"), nil, qualSel),
			container.NewBorder(nil, nil, widget.NewLabel("Resolution:"), nil, resSel),
		),
		statusLbl,
		widget.NewSeparator(),
		container.NewHBox(stopBtn, pauseDlgBtn, layout.NewSpacer(), startBtn),
	)

	dlg := dialog.NewCustom("Screen Cast", "Close", container.NewPadded(content), parent)
	dlg.SetOnClosed(func() {
		// Detach dialog callback only; casting continues in the background until Stop Casting is clicked!
		sess.mu.Lock()
		sess.onStatus = nil
		sess.mu.Unlock()
	})
	fitDialog(dlg, parent, 640, 620)
	dlg.Show()
}
