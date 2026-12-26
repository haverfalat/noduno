package sysmgmt

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/image/bmp"

	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) ScreenshotsActivityView(w state.DeviceContext) fyne.CanvasObject {
	dateList := ui.NewRecordList([]string{"Date", "Screenshots", "Size"}, "No screenshots recorded yet")
	loadDates := func() {
		var groups []protocol.ActivityLogGroup
		b.Request("GET", fmt.Sprintf("/devices/%d/activity/screenshots", w.Device.ID), nil, &groups, func() {
			var rows []ui.Record
			for _, g := range groups {
				d := g.Date
				rows = append(rows, ui.Record{
					Key:      d,
					Cells:    []ui.Cell{ui.Value(d), ui.Value(fmt.Sprint(g.Count)), ui.Value(size(uint64(g.Size)))},
					Activate: func() { b.openScreenshotsViewer(w, d) },
				})
			}
			dateList.Set(rows)
		})
	}
	bar := container.NewHBox(
		ui.Heading("Screenshots"),
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadDates),
	)
	loadDates()
	return container.NewPadded(container.NewBorder(container.NewVBox(bar, widget.NewSeparator()), nil, nil, nil, dateList.Container))
}

func (b *Handler) openScreenshotsViewer(w state.DeviceContext, date string) {
	win := fyne.CurrentApp().NewWindow(fmt.Sprintf("%s / Screenshots %s", w.Device.Host, date))
	statusLbl := ui.MutedLabel("Loading screenshots...")
	imgCanvas := canvas.NewImageFromImage(nil)
	imgCanvas.FillMode = canvas.ImageFillContain
	imgCanvas.ScaleMode = canvas.ImageScaleSmooth

	list := ui.NewRecordList([]string{"Date/Time", "Size"}, "No screenshots for "+date)
	var entries []protocol.ScreenshotEntry
	curIdx := -1
	var curJPEG []byte
	playing := false
	var stopPlay chan struct{}

	loadImage := func(idx int) {
		if idx < 0 || idx >= len(entries) {
			return
		}
		curIdx = idx
		e := entries[idx]
		statusLbl.SetText(fmt.Sprintf("Loading %s (%d/%d)...", e.CapturedAt, idx+1, len(entries)))
		go func() {
			var buf bytes.Buffer
			err := b.API.Download(fmt.Sprintf("/devices/%d/activity/screenshots/%d/image", w.Device.ID, e.ID), &buf)
			if err != nil {
				fyne.Do(func() { statusLbl.SetText("Load error: " + err.Error()) })
				return
			}
			decoded, err := jpeg.Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				fyne.Do(func() { statusLbl.SetText("Decode error: " + err.Error()) })
				return
			}
			fyne.Do(func() {
				if curIdx != idx {
					return
				}
				curJPEG = buf.Bytes()
				imgCanvas.Image = decoded
				imgCanvas.Refresh()
				statusLbl.SetText(fmt.Sprintf("%s | %s | %d / %d", e.CapturedAt, size(uint64(e.SizeBytes)), idx+1, len(entries)))
			})
		}()
	}

	step := func(delta int) {
		if len(entries) == 0 {
			return
		}
		next := curIdx + delta
		if next < 0 {
			next = len(entries) - 1
		} else if next >= len(entries) {
			next = 0
		}
		list.Focus(fmt.Sprint(entries[next].ID))
		loadImage(next)
	}

	var playBtn *widget.Button
	stopSlideshow := func() {
		if playing && stopPlay != nil {
			close(stopPlay)
			stopPlay = nil
			playing = false
			if playBtn != nil {
				playBtn.SetText("Play")
				playBtn.SetIcon(theme.MediaPlayIcon())
			}
		}
	}
	playBtn = widget.NewButtonWithIcon("Play", theme.MediaPlayIcon(), func() {
		if playing {
			stopSlideshow()
			return
		}
		if len(entries) == 0 {
			return
		}
		playing = true
		playBtn.SetText("Pause")
		playBtn.SetIcon(theme.MediaPauseIcon())
		ch := make(chan struct{})
		stopPlay = ch
		go func() {
			tick := time.NewTicker(800 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-ch:
					return
				case <-tick.C:
					fyne.Do(func() { step(1) })
				}
			}
		}()
	})

	exportBMP := widget.NewButtonWithIcon("Export BMP", theme.DownloadIcon(), func() {
		if len(curJPEG) == 0 || curIdx < 0 || curIdx >= len(entries) {
			return
		}
		decoded, err := jpeg.Decode(bytes.NewReader(curJPEG))
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		save := dialog.NewFileSave(func(file fyne.URIWriteCloser, err error) {
			if err != nil || file == nil {
				return
			}
			encErr := bmp.Encode(file, decoded)
			closeErr := file.Close()
			if encErr != nil {
				dialog.ShowError(encErr, win)
			} else if closeErr != nil {
				dialog.ShowError(closeErr, win)
			}
		}, win)
		save.SetFileName(fmt.Sprintf("screenshot-%d.bmp", entries[curIdx].ID))
		ui.FitDialog(save, win, 960, 680)
		save.Show()
	})

	var refreshList func()
	deleteBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if curIdx < 0 || curIdx >= len(entries) {
			return
		}
		stopSlideshow()
		e := entries[curIdx]
		dialog.ShowConfirm("Delete Screenshot", "Delete screenshot from "+e.CapturedAt+"?", func(ok bool) {
			if !ok {
				return
			}
			b.Request("DELETE", fmt.Sprintf("/devices/%d/activity/screenshots/%d", w.Device.ID, e.ID), nil, nil, refreshList)
		}, win)
	})
	deleteBtn.Importance = widget.DangerImportance

	relatedBtn := widget.NewButtonWithIcon("Related Activity", theme.HistoryIcon(), func() {
		if curIdx >= 0 && curIdx < len(entries) {
			b.openActivityTimelineDialog(w, entries[curIdx].CapturedAt)
		}
	})

	refreshList = func() {
		b.Request("GET", fmt.Sprintf("/devices/%d/activity/screenshots?date=%s", w.Device.ID, date), nil, &entries, func() {
			var rows []ui.Record
			for _, e := range entries {
				rows = append(rows, ui.Record{
					Key:   fmt.Sprint(e.ID),
					Cells: []ui.Cell{ui.Value(e.CapturedAt), ui.Value(size(uint64(e.SizeBytes)))},
				})
			}
			list.Set(rows)
			if len(entries) > 0 {
				loadImage(0)
			} else {
				curIdx = -1
				curJPEG = nil
				imgCanvas.Image = nil
				imgCanvas.Refresh()
				statusLbl.SetText("No screenshots")
			}
		})
	}
	list.Changed = func(key string) {
		for i, e := range entries {
			if fmt.Sprint(e.ID) == key {
				loadImage(i)
				break
			}
		}
	}

	win.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		switch ev.Name {
		case fyne.KeyLeft, fyne.KeyUp:
			step(-1)
		case fyne.KeyRight, fyne.KeyDown:
			step(1)
		case fyne.KeySpace:
			playBtn.OnTapped()
		}
	})
	win.SetOnClosed(stopSlideshow)

	controls := container.NewHBox(
		widget.NewButtonWithIcon("Back", theme.NavigateBackIcon(), func() { step(-1) }),
		widget.NewButtonWithIcon("Next", theme.NavigateNextIcon(), func() { step(1) }),
		playBtn,
		relatedBtn,
		layout.NewSpacer(),
		exportBMP,
		deleteBtn,
	)
	split := container.NewHSplit(list.Container, container.NewBorder(controls, statusLbl, nil, nil, imgCanvas))
	split.SetOffset(0.28)
	win.SetContent(container.NewPadded(split))
	win.Resize(fyne.NewSize(1080, 680))
	win.Show()
	refreshList()
}

func (b *Handler) openActivityTimelineDialog(w state.DeviceContext, at string) {
	var tl protocol.ActivityTimeline
	b.Request("GET", fmt.Sprintf("/devices/%d/activity/timeline?at=%s&window=120", w.Device.ID, url.QueryEscape(at)), nil, &tl, func() {
		appList := ui.NewRecordList([]string{"Time", "Application", "Title"}, "No nearby app activity")
		var aRows []ui.Record
		for _, a := range tl.Apps {
			aRows = append(aRows, ui.Record{Key: fmt.Sprint(a.ID), Cells: []ui.Cell{ui.Value(a.StartedAt), ui.Value(a.AppName), ui.Value(a.WindowTitle)}})
		}
		appList.Set(aRows)

		diskList := ui.NewRecordList([]string{"Time", "Event", "Path"}, "No nearby disk events")
		var dRows []ui.Record
		for _, d := range tl.Disk {
			dRows = append(dRows, ui.Record{Key: fmt.Sprint(d.ID), Cells: []ui.Cell{ui.Value(d.EventTime), ui.Value(d.EventType), ui.Value(d.Path1)}})
		}
		diskList.Set(dRows)

		body := container.NewVSplit(
			ui.PanelCard(fmt.Sprintf("Applications around %s", at), "", appList.Container),
			ui.PanelCard(fmt.Sprintf("Disk Activity around %s", at), "", diskList.Container),
		)
		dlg := dialog.NewCustom("Related Activity Timeline", "Close", body, w)
		ui.FitDialog(dlg, w, 780, 520)
		dlg.Show()
	})
}
