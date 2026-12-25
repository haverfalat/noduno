package remote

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

	adminfiles "noduno/internal/admin/files"
	adminmedia "noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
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

func (b *Handler) mediaPlayerView(w state.DeviceContext) fyne.CanvasObject {
	d := w.Device
	scope := state.NewScope()
	w.AddOnClose(scope.Close)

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
			b.BgTasks.Upsert(ui.BgTask{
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
				OnManage: func() { b.OpenDeviceDetails(d) },
				OnStop:   func() { callMedia("media.stop", nil) },
			})
		} else {
			b.BgTasks.Remove(taskID)
		}
		scope.Update(func() {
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
			resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: op, MediaReq: req})
			if err != nil {
				scope.Update(func() { statusLbl.SetText("Error: " + err.Error()) })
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

			if localPath != "" && rawSrc == localPath {
				if st, err := os.Stat(localPath); err == nil && !st.IsDir() {
					scope.Update(func() { statusLbl.SetText("Uploading " + filepath.Base(localPath) + " to " + d.Host + "...") })
					remoteDir := "/tmp"
					if d.OS == "windows" {
						remoteDir = `C:\Users\Public`
					} else if d.OS == "android" {
						remoteDir = "/sdcard/Download"
					}
					remoteDst := adminfiles.RemoteJoin(remoteDir, "noduno-media-"+adminmedia.SanitizeRecordingName(filepath.Base(localPath)))
					f, err := os.Open(localPath)
					if err != nil {
						scope.Update(func() { statusLbl.SetText("Open local file failed: " + err.Error()) })
						return
					}
					stream, err := b.API.OpenSession(d.ID, "files")
					if err != nil {
						_ = f.Close()
						scope.Update(func() { statusLbl.SetText("Upload session failed: " + err.Error()) })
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
						scope.Update(func() {
							statusLbl.SetText(fmt.Sprintf("Uploading %s: %d%% (%s / %s)", filepath.Base(localPath), pct, adminfiles.TransferSize(done), adminfiles.TransferSize(total)))
						})
					})
					_ = f.Close()
					_ = stream.Close()
					if upErr != nil {
						scope.Update(func() { statusLbl.SetText("Upload failed: " + upErr.Error()) })
						return
					}
					req.Source = remoteDst
				}
			}
			resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.play", MediaReq: req})
			if err != nil {
				scope.Update(func() { statusLbl.SetText("Playback error: " + err.Error()) })
				return
			}
			if resp.MediaState != nil {
				applyState(*resp.MediaState)
			}
		}()
	}

	playStartBtn := ui.Primary("Start Playback", theme.MediaPlayIcon(), startPlayback)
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

	go func() {
		callMedia("media.status", nil)
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-scope.Done:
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
