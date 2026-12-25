package remote

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) openDemoCastDialog(parent fyne.Window, initial []protocol.Device) {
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
		"Fullscreen (Locked - disables local mouse & keyboard)",
		"Windowed (Unlocked - viewers can watch in a window)",
	}, nil)
	castModeSel.SetSelected("Fullscreen (Locked - disables local mouse & keyboard)")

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

	sources := adminmedia.ListLocalCastSources()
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
		sources = adminmedia.ListLocalCastSources()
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
	if !adminmedia.HasLocalScreenCapturePermission() {
		permLbl := widget.NewLabel("Screen Recording permission not granted for this build (only Noduno Admin will be visible).")
		permLbl.Wrapping = fyne.TextWrapWord
		permBtn := widget.NewButton("Open Settings", func() {
			if !adminmedia.RequestLocalScreenCapturePermission() {
				adminmedia.OpenLocalScreenRecordingSettings()
			}
		})
		resetBtn := widget.NewButton("Reset TCC", func() {
			adminmedia.ResetLocalScreenRecordingPermission()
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
	sess.api = &b.API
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
		if castModeSel.Selected == "Fullscreen (Locked - disables local mouse & keyboard)" {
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

		if _, err := adminmedia.CaptureLocalSourceJPEG(srcID, qual, maxW); err != nil {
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
		if b.Status != nil {
			b.Status.SetText(fmt.Sprintf("Screen Cast starting (%s, %d FPS)…", mode, fps))
		}

		go b.castToTargets(sess, targets, mode, srcID, fps, ch, statusLbl, syncButtons)
	})
	startBtn.Importance = widget.HighImportance

	stopBtn = widget.NewButtonWithIcon("Stop Casting", theme.MediaStopIcon(), func() {
		sess.stop()
		if b.Status != nil {
			b.Status.SetText("Screen Cast stopped")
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

		sess.mu.Lock()
		sess.onStatus = nil
		sess.mu.Unlock()
	})
	ui.FitDialog(dlg, parent, 640, 620)
	dlg.Show()
}
