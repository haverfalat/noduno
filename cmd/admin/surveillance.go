package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func (b *dashboard) surveillanceView(w *computerWindow) fyne.CanvasObject {
	d := w.device
	scope := newScope()
	w.onClose = append(w.onClose, scope.close)

	statusLabel := widget.NewLabel("Ready")
	statusLabel.Wrapping = fyne.TextTruncate

	var mu sync.Mutex
	autoSaveOn := false
	var screenCtrl *mediaViewControl
	var cameraCtrl *mediaViewControl
	var audioRig *audioControlRig

	updateStatus := func(msg string) {
		scope.update(func() {
			if msg != "" {
				statusLabel.SetText(msg)
			}
		})
	}

	var screenPane fyne.CanvasObject
	if b.available(d, "screen") {
		sv, ctrl := b.screenViewWithControl(d, updateStatus, true)
		screenCtrl = ctrl
		scope.add(sv.scope.close)
		screenPane = sv.content
	} else {
		screenPane = container.NewCenter(widget.NewLabel("Screen unavailable"))
	}

	var cameraPane fyne.CanvasObject
	if b.available(d, "camera") {
		cv, ctrl := b.cameraViewWithControl(d, updateStatus)
		cameraCtrl = ctrl
		scope.add(cv.scope.close)
		cameraPane = cv.content
	} else {
		cameraPane = container.NewCenter(widget.NewLabel("Camera unavailable"))
	}

	var audioDock fyne.CanvasObject
	if b.available(d, "audio") {
		audioRig = b.newAudioControlRig(d, scope, updateStatus, true)
		audioDock = audioRig.ui
	} else {
		audioDock = container.NewCenter(widget.NewLabel("Audio unavailable"))
	}

	var autoSaveBtn *widget.Button
	setAutoSave := func(on bool) {
		mu.Lock()
		autoSaveOn = on
		mu.Unlock()
		if screenCtrl != nil {
			screenCtrl.setAutoRecord(on)
		}
		if cameraCtrl != nil {
			cameraCtrl.setAutoRecord(on)
		}
		if audioRig != nil {
			audioRig.setAutoRecord(on)
		}
		scope.update(func() {
			if autoSaveBtn == nil {
				return
			}
			if on {
				autoSaveBtn.SetText("Auto-Save: ON")
				autoSaveBtn.SetIcon(theme.MediaStopIcon())
				autoSaveBtn.Importance = widget.DangerImportance
				statusLabel.SetText("REC active")
			} else {
				autoSaveBtn.SetText("Auto-Save: OFF")
				autoSaveBtn.SetIcon(theme.MediaRecordIcon())
				autoSaveBtn.Importance = widget.HighImportance
				statusLabel.SetText("Saved")
			}
		})
	}

	autoSaveBtn = primary("Auto-Save: OFF", theme.MediaRecordIcon(), func() {
		mu.Lock()
		next := !autoSaveOn
		mu.Unlock()
		setAutoSave(next)
	})

	snapAllBtn := widget.NewButtonWithIcon("Snapshot All", theme.DocumentSaveIcon(), func() {
		var saved []string
		if screenCtrl != nil {
			if p, err := screenCtrl.snapshot(); err == nil && p != "" {
				saved = append(saved, filepath.Base(p))
			}
		}
		if cameraCtrl != nil {
			if p, err := cameraCtrl.snapshot(); err == nil && p != "" {
				saved = append(saved, filepath.Base(p))
			}
		}
		if len(saved) == 0 {
			updateStatus("No live frame")
			return
		}
		updateStatus(fmt.Sprintf("Saved %s", strings.Join(saved, ", ")))
	})

	openDirBtn := widget.NewButtonWithIcon("Recordings", theme.FolderOpenIcon(), func() {
		openRecordingsFolder(recordingsDirDisplay(d.Host))
	})

	topBar := container.NewVBox(
		container.NewBorder(nil, nil, container.NewHBox(autoSaveBtn, snapAllBtn, openDirBtn), statusLabel, nil),
		widget.NewSeparator(),
	)

	videoSplit := container.NewHSplit(screenPane, cameraPane)
	videoSplit.Offset = 0.58

	mainSplit := container.NewVSplit(videoSplit, audioDock)
	mainSplit.Offset = 0.68

	return container.NewBorder(topBar, nil, nil, nil, mainSplit)
}
