package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

func formatClock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(sec)
	m := total / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d", m, s)
}

func (b *dashboard) mediaPlayerView(w *computerWindow) fyne.CanvasObject {
	d := w.device
	scope := newScope()
	w.onClose = append(w.onClose, scope.close)

	sourceEntry := widget.NewEntry()
	sourceEntry.SetPlaceHolder("Remote file path (e.g. C:\\Media\\clip.mp4) or https://... URL")

	localPath := ""
	browseLocal := widget.NewButtonWithIcon("Pick Local File", theme.FolderOpenIcon(), func() {
		dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
			if err != nil || r == nil {
				return
			}
			p := r.URI().Path()
			_ = r.Close()
			localPath = p
			sourceEntry.SetText(p)
		}, w)
	})

	kindSel := widget.NewSelect([]string{"Video", "Audio (Background)"}, nil)
	kindSel.SetSelected("Video")

	modeSel := widget.NewSelect([]string{"Fullscreen Locked (No Exit)", "Windowed (Admin-Controlled)", "Normal Window"}, nil)
	modeSel.SetSelected("Fullscreen Locked (No Exit)")

	keepOpenChk := widget.NewCheck("Keep open at end (admin closes)", nil)
	keepOpenChk.SetChecked(true)
	loopChk := widget.NewCheck("Loop", nil)
	lockInputChk := widget.NewCheck("Lock keyboard & mouse", nil)

	volSlider := widget.NewSlider(0, 100)
	volSlider.Step = 1
	volSlider.SetValue(80)
	volLbl := widget.NewLabel("80%")
	volSlider.OnChanged = func(v float64) { volLbl.SetText(fmt.Sprintf("%.0f%%", v)) }

	statusLbl := widget.NewLabel("Idle")
	statusLbl.Wrapping = fyne.TextWrapWord
	posBar := widget.NewProgressBar()
	timeLbl := widget.NewLabel("00:00 / 00:00")

	var mu sync.Mutex
	var curState protocol.MediaPlayState

	var playPauseBtn *widget.Button
	var muteBtn *widget.Button
	taskID := fmt.Sprintf("media:%d", d.ID)
	var callMedia func(op string, req *protocol.MediaPlayRequest)

	applyState := func(st protocol.MediaPlayState) {
		mu.Lock()
		curState = st
		mu.Unlock()
		if st.Active {
			prog := -1.0
			if st.DurationSec > 0 {
				prog = min(1.0, st.PositionSec/st.DurationSec)
			}
			lbl := fmt.Sprintf("Media (%s): %s [%s/%s]", d.Host, st.Title, formatClock(st.PositionSec), formatClock(st.DurationSec))
			if st.Ended {
				lbl = fmt.Sprintf("Media (%s): %s [Ended]", d.Host, st.Title)
			} else if !st.Playing {
				lbl = fmt.Sprintf("Media (%s): %s [Paused]", d.Host, st.Title)
			}
			paused := !st.Playing
			b.bgTasks.Upsert(bgTask{
				ID:       taskID,
				Icon:     theme.MediaPlayIcon(),
				Label:    lbl,
				Progress: prog,
				Paused:   paused,
				OnPause: func() {
					if paused {
						callMedia("media.resume", nil)
					} else {
						callMedia("media.pause", nil)
					}
				},
				OnManage: func() { b.deviceDetails(d) },
				OnStop:   func() { callMedia("media.stop", nil) },
			})
		} else {
			b.bgTasks.Remove(taskID)
		}
		scope.update(func() {
			if !st.Active {
				if st.Error != "" {
					statusLbl.SetText("Playback error: " + st.Error)
				} else {
					statusLbl.SetText("Idle")
				}
				posBar.SetValue(0)
				timeLbl.SetText("00:00 / 00:00")
				if playPauseBtn != nil {
					playPauseBtn.SetText("Play")
					playPauseBtn.SetIcon(theme.MediaPlayIcon())
				}
				return
			}
			stateWord := "Playing"
			if st.Ended {
				stateWord = "Ended (held open)"
			} else if !st.Playing {
				stateWord = "Paused"
			}
			who := ""
			if st.Controller != "" {
				who = " | Controlled by " + st.Controller
			}
			errSuffix := ""
			if st.Error != "" {
				errSuffix = " | Error: " + st.Error
			}
			statusLbl.SetText(fmt.Sprintf("%s: %s (%s)%s%s", stateWord, st.Title, st.Mode, who, errSuffix))
			if st.DurationSec > 0 {
				posBar.SetValue(min(1.0, st.PositionSec/st.DurationSec))
			} else {
				posBar.SetValue(0)
			}
			timeLbl.SetText(formatClock(st.PositionSec) + " / " + formatClock(st.DurationSec))
			if playPauseBtn != nil {
				if st.Playing {
					playPauseBtn.SetText("Pause")
					playPauseBtn.SetIcon(theme.MediaPauseIcon())
				} else {
					playPauseBtn.SetText("Resume")
					playPauseBtn.SetIcon(theme.MediaPlayIcon())
				}
			}
			if muteBtn != nil {
				if st.Muted {
					muteBtn.SetText("Unmute")
				} else {
					muteBtn.SetText("Mute")
				}
			}
		})
	}

	callMedia = func(op string, req *protocol.MediaPlayRequest) {
		go func() {
			resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: op, MediaReq: req})
			if err != nil {
				scope.update(func() { statusLbl.SetText("Error: " + err.Error()) })
				return
			}
			if resp.MediaState != nil {
				applyState(*resp.MediaState)
			}
		}()
	}

	startPlayback := func() {
		rawSrc := strings.TrimSpace(sourceEntry.Text)
		if rawSrc == "" {
			dialog.ShowInformation("Media Player", "Enter a remote file path, URL, or pick a local file first.", w)
			return
		}
		kind := "video"
		if strings.HasPrefix(kindSel.Selected, "Audio") {
			kind = "audio"
		}
		mode := "fullscreen_locked"
		switch modeSel.Selected {
		case "Windowed (Admin-Controlled)":
			mode = "windowed_locked"
		case "Normal Window":
			mode = "windowed"
		}
		req := &protocol.MediaPlayRequest{
			Kind:          kind,
			Source:        rawSrc,
			Title:         filepath.Base(rawSrc),
			Mode:          mode,
			LockInput:     lockInputChk.Checked,
			KeepOpenAtEnd: keepOpenChk.Checked,
			Loop:          loopChk.Checked,
			Volume:        int(volSlider.Value),
			Muted:         false,
		}
		statusLbl.SetText("Starting playback...")

		go func() {
			// If the user picked an existing local file, upload it to remote temp dir first.
			if localPath != "" && rawSrc == localPath {
				if st, err := os.Stat(localPath); err == nil && !st.IsDir() {
					scope.update(func() { statusLbl.SetText("Uploading " + filepath.Base(localPath) + " to " + d.Host + "...") })
					remoteDir := "/tmp"
					if d.OS == "windows" {
						remoteDir = `C:\Users\Public`
					} else if d.OS == "android" {
						remoteDir = "/sdcard/Download"
					}
					remoteDst := remoteJoin(remoteDir, "noduno-media-"+sanitizeRecordingName(filepath.Base(localPath)))
					f, err := os.Open(localPath)
					if err != nil {
						scope.update(func() { statusLbl.SetText("Open local file failed: " + err.Error()) })
						return
					}
					stream, err := b.api.OpenSession(d.ID, "files")
					if err != nil {
						_ = f.Close()
						scope.update(func() { statusLbl.SetText("Upload session failed: " + err.Error()) })
						return
					}
					var lastUp time.Time
					_, upErr := stream.UploadFile(f, protocol.FilesFrame{Op: "upload", Path: remoteDst, Total: st.Size(), Transfer: protocol.NewID(), Offset: -1}, func(done, total int64) {
						now := time.Now()
						if now.Sub(lastUp) < 120*time.Millisecond && done != total {
							return
						}
						lastUp = now
						pct := 0
						if total > 0 {
							pct = int((done * 100) / total)
						}
						scope.update(func() {
							statusLbl.SetText(fmt.Sprintf("Uploading %s: %d%% (%s / %s)", filepath.Base(localPath), pct, transferSize(done), transferSize(total)))
						})
					})
					_ = f.Close()
					_ = stream.Close()
					if upErr != nil {
						scope.update(func() { statusLbl.SetText("Upload failed: " + upErr.Error()) })
						return
					}
					req.Source = remoteDst
				}
			}
			resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.play", MediaReq: req})
			if err != nil {
				scope.update(func() { statusLbl.SetText("Playback error: " + err.Error()) })
				return
			}
			if resp.MediaState != nil {
				applyState(*resp.MediaState)
			}
		}()
	}

	playStartBtn := primary("Start Playback", theme.MediaPlayIcon(), startPlayback)
	playPauseBtn = widget.NewButtonWithIcon("Pause", theme.MediaPauseIcon(), func() {
		mu.Lock()
		st := curState
		mu.Unlock()
		if !st.Active {
			startPlayback()
			return
		}
		if st.Playing {
			callMedia("media.pause", nil)
		} else {
			callMedia("media.resume", nil)
		}
	})
	rewBtn := widget.NewButton("-10s", func() { callMedia("media.seek", &protocol.MediaPlayRequest{SeekDeltaSec: -10}) })
	fwdBtn := widget.NewButton("+10s", func() { callMedia("media.seek", &protocol.MediaPlayRequest{SeekDeltaSec: 10}) })
	muteBtn = widget.NewButtonWithIcon("Mute", theme.VolumeMuteIcon(), func() {
		mu.Lock()
		nextMute := !curState.Muted
		mu.Unlock()
		callMedia("media.mute", &protocol.MediaPlayRequest{Muted: nextMute})
	})
	stopBtn := widget.NewButtonWithIcon("Stop & Close", theme.MediaStopIcon(), func() {
		callMedia("media.stop", nil)
	})
	stopBtn.Importance = widget.DangerImportance

	volSlider.OnChangeEnded = func(v float64) {
		mu.Lock()
		active := curState.Active
		mu.Unlock()
		if active {
			callMedia("media.volume", &protocol.MediaPlayRequest{Volume: int(v)})
		}
	}

	// Synchronize live state across multiple admins every 2s while tab is open.
	go func() {
		callMedia("media.status", nil)
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-scope.done:
				return
			case <-t.C:
				if d.Online {
					callMedia("media.status", nil)
				}
			}
		}
	}()

	setupCard := widget.NewCard("Media Source & Playback Mode", "", container.NewVBox(
		container.NewBorder(nil, nil, nil, browseLocal, sourceEntry),
		container.NewGridWithColumns(2,
			container.NewBorder(nil, nil, widget.NewLabel("Type"), nil, kindSel),
			container.NewBorder(nil, nil, widget.NewLabel("Window"), nil, modeSel),
		),
		container.NewHBox(keepOpenChk, loopChk, lockInputChk),
		container.NewHBox(playStartBtn),
	))

	controlsCard := widget.NewCard("Synchronized Remote Controls", "All admins viewing this device see and control the same live playback.", container.NewVBox(
		statusLbl,
		container.NewBorder(nil, nil, nil, timeLbl, posBar),
		container.NewHBox(playPauseBtn, rewBtn, fwdBtn, muteBtn, stopBtn),
		container.NewBorder(nil, nil, widget.NewLabel("Volume"), volLbl, volSlider),
	))

	return container.NewPadded(container.NewVScroll(container.NewVBox(setupCard, controlsCard)))
}

func (b *dashboard) openBroadcastMediaDialog(parent fyne.Window, targets []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	var online []protocol.Device
	for _, d := range targets {
		if d.Online && b.available(d, "sysmgmt") {
			online = append(online, d)
		}
	}
	if len(online) == 0 {
		dialog.ShowInformation("Broadcast Media", "No online devices selected.", parent)
		return
	}

	sourceEntry := widget.NewEntry()
	sourceEntry.SetPlaceHolder("Remote path, https:// URL, or pick a local file")
	localPath := ""
	browseLocal := widget.NewButtonWithIcon("Pick Local File", theme.FolderOpenIcon(), func() {
		dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
			if err != nil || r == nil {
				return
			}
			p := r.URI().Path()
			_ = r.Close()
			localPath = p
			sourceEntry.SetText(p)
		}, parent)
	})

	kindSel := widget.NewSelect([]string{"Video", "Audio (Background)"}, nil)
	kindSel.SetSelected("Video")
	modeSel := widget.NewSelect([]string{"Fullscreen Locked (No Exit)", "Windowed (Admin-Controlled)", "Normal Window"}, nil)
	modeSel.SetSelected("Fullscreen Locked (No Exit)")
	keepOpenChk := widget.NewCheck("Keep open at end (admin closes)", nil)
	keepOpenChk.SetChecked(true)
	loopChk := widget.NewCheck("Loop", nil)
	volSlider := widget.NewSlider(0, 100)
	volSlider.Step = 1
	volSlider.SetValue(80)

	const taskID = "broadcast:media"
	var dlg dialog.Dialog
	startBtn := primary("Start Background Media", theme.MediaPlayIcon(), func() {
		rawSrc := strings.TrimSpace(sourceEntry.Text)
		if rawSrc == "" {
			dialog.ShowInformation("Broadcast Media", "Enter a remote path, URL, or pick a local file.", parent)
			return
		}
		kind := "video"
		if strings.HasPrefix(kindSel.Selected, "Audio") {
			kind = "audio"
		}
		mode := "fullscreen_locked"
		switch modeSel.Selected {
		case "Windowed (Admin-Controlled)":
			mode = "windowed_locked"
		case "Normal Window":
			mode = "windowed"
		}
		title := filepath.Base(rawSrc)
		baseReq := protocol.MediaPlayRequest{
			Kind:          kind,
			Source:        rawSrc,
			Title:         title,
			Mode:          mode,
			KeepOpenAtEnd: keepOpenChk.Checked,
			Loop:          loopChk.Checked,
			Volume:        int(volSlider.Value),
		}
		pickedLocal := localPath

		var pausedMu sync.Mutex
		isPaused := false
		var togglePause func()
		stopAll := func() {
			b.bgTasks.Remove(taskID)
			go func() {
				var wg sync.WaitGroup
				for _, dev := range online {
					wg.Add(1)
					go func(id int64) {
						defer wg.Done()
						_, _ = b.sysMgmtCall(id, protocol.SysMgmtFrame{Op: "media.stop"})
					}(dev.ID)
				}
				wg.Wait()
			}()
		}
		liveLbl := fmt.Sprintf("Broadcast Media (%d devices): %s", len(online), title)
		togglePause = func() {
			pausedMu.Lock()
			nextPaused := !isPaused
			isPaused = nextPaused
			pausedMu.Unlock()
			op := "media.pause"
			if !nextPaused {
				op = "media.resume"
			}
			b.bgTasks.Upsert(bgTask{
				ID:       taskID,
				Icon:     theme.MediaPlayIcon(),
				Label:    liveLbl,
				Progress: -1,
				Paused:   nextPaused,
				OnPause:  togglePause,
				OnStop:   stopAll,
			})
			go func() {
				for _, dev := range online {
					go func(id int64) { _, _ = b.sysMgmtCall(id, protocol.SysMgmtFrame{Op: op}) }(dev.ID)
				}
			}()
		}

		b.bgTasks.Upsert(bgTask{
			ID:       taskID,
			Icon:     theme.MediaPlayIcon(),
			Label:    fmt.Sprintf("Starting Media on %d devices: %s", len(online), title),
			Progress: 0,
			OnPause:  togglePause,
			OnStop:   stopAll,
		})
		if dlg != nil {
			dlg.Hide()
		}

		go func() {
			var okMu sync.Mutex
			started := 0
			var wg sync.WaitGroup
			for _, dev := range online {
				wg.Add(1)
				go func(d protocol.Device) {
					defer wg.Done()
					req := baseReq
					if pickedLocal != "" && rawSrc == pickedLocal {
						st, err := os.Stat(pickedLocal)
						if err != nil || st.IsDir() {
							return
						}
						remoteDir := "/tmp"
						if d.OS == "windows" {
							remoteDir = `C:\Users\Public`
						} else if d.OS == "android" {
							remoteDir = "/sdcard/Download"
						}
						remoteDst := remoteJoin(remoteDir, "noduno-media-"+sanitizeRecordingName(filepath.Base(pickedLocal)))
						f, err := os.Open(pickedLocal)
						if err != nil {
							return
						}
						stream, err := b.api.OpenSession(d.ID, "files")
						if err != nil {
							_ = f.Close()
							return
						}
						var lastUp time.Time
						_, upErr := stream.UploadFile(f, protocol.FilesFrame{Op: "upload", Path: remoteDst, Total: st.Size(), Transfer: protocol.NewID(), Offset: -1}, func(done, total int64) {
							now := time.Now()
							if now.Sub(lastUp) < 150*time.Millisecond && done != total {
								return
							}
							lastUp = now
							prog := 0.0
							if total > 0 {
								prog = float64(done) / float64(total)
							}
							b.bgTasks.Upsert(bgTask{
								ID:       taskID,
								Icon:     theme.UploadIcon(),
								Label:    fmt.Sprintf("Uploading %s to %s (%d%%)", title, d.Host, int(prog*100)),
								Progress: prog,
								OnStop:   stopAll,
							})
						})
						_ = f.Close()
						_ = stream.Close()
						if upErr != nil {
							return
						}
						req.Source = remoteDst
					}
					if _, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.play", MediaReq: &req}); err == nil {
						okMu.Lock()
						started++
						okMu.Unlock()
					}
				}(dev)
			}
			wg.Wait()
			if started == 0 {
				b.bgTasks.Remove(taskID)
				if b.notifs != nil {
					fyne.Do(func() { b.notifs.Add("error", "Broadcast Media", "Failed to start playback on any target device") })
				}
				return
			}
			liveLbl = fmt.Sprintf("Broadcast Media (%d / %d devices): %s", started, len(online), title)
			b.bgTasks.Upsert(bgTask{
				ID:       taskID,
				Icon:     theme.MediaPlayIcon(),
				Label:    liveLbl,
				Progress: -1,
				Paused:   false,
				OnPause:  togglePause,
				OnStop:   stopAll,
			})
		}()
	})

	body := container.NewVBox(
		container.NewBorder(nil, nil, nil, browseLocal, sourceEntry),
		container.NewGridWithColumns(2,
			container.NewBorder(nil, nil, widget.NewLabel("Type"), nil, kindSel),
			container.NewBorder(nil, nil, widget.NewLabel("Window"), nil, modeSel),
		),
		container.NewHBox(keepOpenChk, loopChk),
		container.NewBorder(nil, nil, widget.NewLabel("Volume"), nil, volSlider),
		startBtn,
	)
	dlg = dialog.NewCustom(fmt.Sprintf("Broadcast Media (%d devices)", len(online)), "Cancel", body, parent)
	fitDialog(dlg, parent, 560, 290)
	dlg.Show()
}
