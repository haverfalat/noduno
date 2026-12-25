package remote

import (
	"image"
	"path/filepath"

	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
)

func cameraRecorder(scope *state.ViewScope, host string, fps func() int, notifySave func(string)) (*adminmedia.VideoSegmentRecorder, *widget.Button, func(), func()) {
	rec := adminmedia.NewVideoSegmentRecorder(host, "camera", 15)
	var recBtn *widget.Button
	updateRecBtn := func(active bool) {
		scope.Update(func() {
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
			notifySave("Saved camera recording: " + filepath.Base(path))
		}
	}
	startRec := func() {
		if rec.Active() {
			return
		}
		rec.Start(min(fps(), 30))
		updateRecBtn(true)
		notifySave("Recording camera to " + adminmedia.RecordingsDirDisplay(host))
	}
	scope.Add(stopRec)
	recBtn = widget.NewButtonWithIcon("Record", theme.MediaRecordIcon(), func() {
		if rec.Active() {
			stopRec()
		} else {
			startRec()
		}
	})
	return rec, recBtn, startRec, stopRec
}

func saveCameraSnapshot(host string, im image.Image, notifySave func(string)) (string, error) {
	path, err := adminmedia.SaveSnapshotImage(host, "camera", im)
	if err != nil {
		notifySave("Camera snapshot failed: " + err.Error())
		return "", err
	}
	notifySave("Saved camera photo: " + filepath.Base(path))
	return path, nil
}
