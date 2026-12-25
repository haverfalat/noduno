package remote

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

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

func (b *Handler) buildCastBar() *fyne.Container {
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
		n, mode, fps := len(sess.targets), sess.mode, sess.fps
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

	pauseBtn = widget.NewButtonWithIcon("Pause", theme.MediaPauseIcon(), func() { sess.togglePause() })
	manageBtn = widget.NewButtonWithIcon("Manage…", theme.SettingsIcon(), func() { b.openDemoCastDialog(b.Window, nil) })
	stopBtn = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), func() { sess.stop() })
	stopBtn.Importance = widget.DangerImportance

	bar.Objects = []fyne.CanvasObject{lbl, layout.NewSpacer(), pauseBtn, manageBtn, stopBtn}
	bar.Hide()

	sess.mu.Lock()
	sess.api = &b.API
	sess.onBarSync = syncBar
	sess.mu.Unlock()
	return bar
}

func (b *Handler) buildTargetPicker(initial []protocol.Device, onlineOnly bool) (fyne.CanvasObject, func() []protocol.Device) {
	groupNames := make([]string, 0, len(b.Data().Groups))
	for _, g := range b.Data().Groups {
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
		for _, d := range b.Data().Devices {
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

	for _, dev := range b.Data().Devices {
		d := dev
		st := "offline"
		if d.Online {
			st = "online"
		}
		chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s · %s)", d.Host, d.Group, platform(d.OS), st), func(on bool) {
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

	pickerUI := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Target Scope", modeSelect),
			widget.NewFormItem("Device Group", groupSelect),
		),
		deviceScroll,
		targetSummary,
	)
	return pickerUI, resolveTargets
}
