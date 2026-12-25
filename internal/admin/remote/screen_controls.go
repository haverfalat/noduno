package remote

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	adminplatform "noduno/internal/admin/platform"
	"noduno/pkg/protocol"
)

func (s *screenSession) updateRecBtn(active bool) {
	s.scope.Update(func() {
		if s.recBtn == nil {
			return
		}
		if active {
			s.recBtn.SetText("Stop Rec")
			s.recBtn.SetIcon(theme.MediaStopIcon())
			s.recBtn.Importance = widget.DangerImportance
		} else {
			s.recBtn.SetText("Record")
			s.recBtn.SetIcon(theme.MediaRecordIcon())
			s.recBtn.Importance = widget.MediumImportance
		}
	})
}

func (s *screenSession) stopRec() {
	if !s.rec.Active() {
		return
	}
	path := s.rec.Stop()
	s.updateRecBtn(false)
	if path != "" {
		s.notifySave("Saved screen recording: " + filepath.Base(path))
	}
}

func (s *screenSession) startRec() {
	if s.rec.Active() {
		return
	}
	s.rec.Start(min(s.fpsVal, 30))
	s.updateRecBtn(true)
	s.notifySave("Recording screen to " + adminmedia.RecordingsDirDisplay(s.d.Host))
}

func (s *screenSession) buildToolbar(showSysAudio bool) *fyne.Container {
	zoom := widget.NewCheck("Actual size", func(on bool) {
		s.zoomed = on
		s.resizeView()
		if !on {
			s.vp.ScrollToTop()
			s.vp.Offset = fyne.Position{}
			s.vp.Refresh()
		}
	})

	s.dispSelect = widget.NewSelect([]string{"Primary"}, func(val string) {
		for idx, disp := range s.displays {
			if formatDisplayLabel(idx, disp) == val {
				s.dispID = disp.ID
				s.layoutVal = "single"
				s.sendConfig()
				return
			}
		}
	})
	s.fpsSelect = widget.NewSelect([]string{"5 FPS", "8 FPS", "10 FPS", "12 FPS", "15 FPS", "24 FPS", "30 FPS", "60 FPS"}, func(val string) {
		if n, err := strconv.Atoi(strings.TrimSuffix(val, " FPS")); err == nil {
			if !s.inPreset {
				s.userFPS = true
			}
			s.fpsVal = n
			s.sendConfig()
		}
	})
	s.inPreset = true
	s.fpsSelect.SetSelected("30 FPS")
	s.inPreset = false

	s.qualSelect = widget.NewSelect([]string{"Quality: 40%", "Quality: 45%", "Quality: 60%", "Quality: 75%", "Quality: 85%", "Quality: 90%", "Quality: 100%"}, func(val string) {
		trimmed := strings.TrimSuffix(strings.TrimPrefix(val, "Quality: "), "%")
		if n, err := strconv.Atoi(trimmed); err == nil {
			s.qualityVal = n
			s.sendConfig()
		}
	})
	s.qualSelect.SetSelected("Quality: 75%")

	s.scaleSelect = widget.NewSelect([]string{"Scale: 50%", "Scale: 75%", "Scale: 100%"}, func(val string) {
		trimmed := strings.TrimSuffix(strings.TrimPrefix(val, "Scale: "), "%")
		if n, err := strconv.Atoi(trimmed); err == nil {
			s.scaleVal = float64(n) / 100.0
			s.sendConfig()
		}
	})
	s.scaleSelect.SetSelected("Scale: 75%")

	s.compSelect = widget.NewSelect([]string{"JPEG", "PNG"}, func(val string) {
		s.compVal = strings.ToLower(val)
		if s.compVal == "png" {
			s.qualSelect.Disable()
		} else {
			s.qualSelect.Enable()
		}
		s.sendConfig()
	})
	s.compSelect.SetSelected("JPEG")

	s.layoutSelect = widget.NewSelect([]string{"Single display", "Side-by-side (All)", "Stacked (All)", "Grid (All)"}, func(val string) {
		switch val {
		case "Side-by-side (All)":
			s.layoutVal = "side_by_side"
			s.dispSelect.Disable()
		case "Stacked (All)":
			s.layoutVal = "stacked"
			s.dispSelect.Disable()
		case "Grid (All)":
			s.layoutVal = "grid"
			s.dispSelect.Disable()
		default:
			s.layoutVal = "single"
			s.dispSelect.Enable()
		}
		s.sendConfig()
	})
	s.layoutSelect.SetSelected("Single display")
	s.layoutSelect.Hide()

	presetSelect := widget.NewSelect([]string{"Balanced", "Ultra 60 FPS", "Crisp 60 FPS", "High quality", "Low bandwidth", "Maximum quality (PNG)"}, func(val string) {
		s.userFPS = true
		switch val {
		case "Ultra 60 FPS":
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 60, 86, 1.0, "jpeg"
		case "Crisp 60 FPS":
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 60, 96, 1.0, "jpeg"
		case "Low bandwidth":
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 10, 50, 0.5, "jpeg"
		case "High quality":
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 60, 90, 1.0, "jpeg"
		case "Maximum quality (PNG)":
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 30, 100, 1.0, "png"
		default:
			s.fpsVal, s.qualityVal, s.scaleVal, s.compVal = 30, 82, 0.85, "jpeg"
		}
		s.inPreset = true
		s.fpsSelect.SetSelected(fmt.Sprintf("%d FPS", s.fpsVal))
		s.qualSelect.SetSelected(fmt.Sprintf("Quality: %d%%", s.qualityVal))
		s.scaleSelect.SetSelected(fmt.Sprintf("Scale: %.0f%%", s.scaleVal*100))
		s.compSelect.SetSelected(strings.ToUpper(s.compVal))
		s.inPreset = false
		s.sendConfig()
	})
	s.inPreset = true
	presetSelect.SetSelected("Balanced")
	s.inPreset = false
	s.userFPS = false

	refreshDisps := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), func() {
		s.send(protocol.ScreenFrame{Kind: "displays"})
	})
	ctrlCheck := widget.NewCheck("Control", func(v bool) { s.controlOn = v })
	ctrlCheck.SetChecked(true)
	clipCheck := widget.NewCheck("Clipboard Sync", func(v bool) { s.syncClip = v; s.sendConfig() })
	sendClipBtn := widget.NewButtonWithIcon("Paste", theme.ContentPasteIcon(), func() {
		if txt := fyne.CurrentApp().Clipboard().Content(); txt != "" {
			s.lastClip = txt
			s.send(protocol.ScreenFrame{Kind: "clipboard", Clipboard: txt})
		}
	})
	shotBtn := widget.NewButtonWithIcon("Screenshot", theme.DocumentSaveIcon(), func() { _, _ = s.takeSnapshot() })
	s.recBtn = widget.NewButtonWithIcon("Record", theme.MediaRecordIcon(), func() {
		if s.rec.Active() {
			s.stopRec()
		} else {
			s.startRec()
		}
	})
	folderBtn := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		adminplatform.OpenRecordingsFolder(adminmedia.RecordingsDirDisplay(s.d.Host))
	})

	items := []fyne.CanvasObject{
		s.dispSelect, refreshDisps, s.layoutSelect, presetSelect, zoom,
		s.fpsSelect, s.qualSelect, s.scaleSelect, s.compSelect, ctrlCheck, clipCheck,
	}
	if showSysAudio && s.b.Available(s.d, "audio") {
		items = append(items, s.buildSysAudioCheck())
	}
	items = append(items, sendClipBtn, s.buildShortcutsButton(), shotBtn, s.recBtn, folderBtn, s.buildFullscreenButton())
	return container.NewHBox(items...)
}

func (s *screenSession) buildShortcutsButton() *widget.Button {
	var btn *widget.Button
	btn = widget.NewButton("Keys", func() {
		items := []*fyne.MenuItem{
			fyne.NewMenuItem("Win / Super Key", func() { s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(desktop.KeySuperLeft)}) }),
			fyne.NewMenuItem("Win + R (Run)", func() {
				s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "R", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Win + E (Explorer)", func() {
				s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "E", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Win + D (Desktop)", func() {
				s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: "D", Modifiers: []string{"super"}})
			}),
			fyne.NewMenuItem("Alt + Tab", func() {
				s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(fyne.KeyTab), Modifiers: []string{"alt"}})
			}),
			fyne.NewMenuItem("Ctrl + Shift + Esc (Task Mgr)", func() {
				s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(fyne.KeyEscape), Modifiers: []string{"ctrl", "shift"}})
			}),
		}
		c := fyne.CurrentApp().Driver().CanvasForObject(btn)
		if c == nil {
			c = s.b.Window.Canvas()
		}
		m := widget.NewPopUpMenu(fyne.NewMenu("", items...), c)
		m.ShowAtPosition(fyne.CurrentApp().Driver().AbsolutePositionForObject(btn).Add(fyne.NewPos(0, btn.Size().Height)))
	})
	return btn
}
