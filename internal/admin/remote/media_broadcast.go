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
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) openBroadcastMediaDialog(parent fyne.Window, targets []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	var online []protocol.Device
	for _, d := range targets {
		if d.Online && b.Available(d, "sysmgmt") {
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
	startBtn := ui.Primary("Start Background Media", theme.MediaPlayIcon(), func() {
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
			b.BgTasks.Remove(taskID)
			go func() {
				var wg sync.WaitGroup
				for _, dev := range online {
					wg.Add(1)
					go func(id int64) {
						defer wg.Done()
						_, _ = b.SysMgmtCall(id, protocol.SysMgmtFrame{Op: "media.stop"})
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
			b.BgTasks.Upsert(ui.BgTask{
				ID: taskID, Icon: theme.MediaPlayIcon(), Label: liveLbl,
				Progress: -1, Paused: nextPaused, OnPause: togglePause, OnStop: stopAll,
			})
			go func() {
				for _, dev := range online {
					go func(id int64) { _, _ = b.SysMgmtCall(id, protocol.SysMgmtFrame{Op: op}) }(dev.ID)
				}
			}()
		}

		b.BgTasks.Upsert(ui.BgTask{
			ID: taskID, Icon: theme.MediaPlayIcon(),
			Label:    fmt.Sprintf("Starting Media on %d devices: %s", len(online), title),
			Progress: 0, OnPause: togglePause, OnStop: stopAll,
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
						remoteDst := adminfiles.RemoteJoin(remoteDir, "noduno-media-"+adminmedia.SanitizeRecordingName(filepath.Base(pickedLocal)))
						f, err := os.Open(pickedLocal)
						if err != nil {
							return
						}
						stream, err := b.API.OpenSession(d.ID, "files")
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
							b.BgTasks.Upsert(ui.BgTask{
								ID: taskID, Icon: theme.UploadIcon(),
								Label:    fmt.Sprintf("Uploading %s to %s (%d%%)", title, d.Host, int(prog*100)),
								Progress: prog, OnStop: stopAll,
							})
						})
						_ = f.Close()
						_ = stream.Close()
						if upErr != nil {
							return
						}
						req.Source = remoteDst
					}
					if _, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.play", MediaReq: &req}); err == nil {
						okMu.Lock()
						started++
						okMu.Unlock()
					}
				}(dev)
			}
			wg.Wait()
			if started == 0 {
				b.BgTasks.Remove(taskID)
				if b.Notifs != nil {
					fyne.Do(func() { b.Notifs.Add("error", "Broadcast Media", "Failed to start playback on any target device") })
				}
				return
			}
			liveLbl = fmt.Sprintf("Broadcast Media (%d / %d devices): %s", started, len(online), title)
			b.BgTasks.Upsert(ui.BgTask{
				ID: taskID, Icon: theme.MediaPlayIcon(), Label: liveLbl,
				Progress: -1, Paused: false, OnPause: togglePause, OnStop: stopAll,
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
	ui.FitDialog(dlg, parent, 560, 290)
	dlg.Show()
}
