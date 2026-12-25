package remote

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminmedia "noduno/internal/admin/media"
	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

func (b *Handler) cameraView(d protocol.Device) state.SessionView {
	sv, _ := b.cameraViewWithControl(d, nil)
	return sv
}

func (b *Handler) cameraViewWithControl(d protocol.Device, onSave func(string)) (state.SessionView, *mediaViewControl) {
	scope := state.NewScope()
	preview := canvas.NewImageFromImage(nil)
	preview.FillMode = canvas.ImageFillContain
	preview.ScaleMode = canvas.ImageScaleFastest

	status := widget.NewLabel("Connecting to camera service…")
	deviceInfo := widget.NewLabel("No camera selected")

	var mu sync.Mutex
	var activeStream *client.Stream
	var devices []protocol.CameraDevice
	var latestImg image.Image
	selectedID := ""
	streaming := false
	fpsVal := 30
	reqW, reqH := 1280, 720
	qualVal := 75
	rotAngle := 0
	var autoRecord atomic.Bool
	notifySave := func(msg string) {
		scope.Update(func() { status.SetText(msg) })
		if onSave != nil {
			onSave(msg)
		}
	}
	rec, recBtn, startRec, stopRec := cameraRecorder(scope, d.Host, func() int { return fpsVal }, notifySave)

	controls, queueAck := cameraControlQueue(scope)
	send := func(f protocol.CameraFrame) {
		mu.Lock()
		st := activeStream
		mu.Unlock()
		if st != nil {
			select {
			case controls <- cameraControl{st, f}:
			default:
				st.Close()
			}
		}
	}
	sendStart := func() {
		send(protocol.CameraFrame{Kind: "start", MediaV2: true, Device: selectedID, Width: reqW, Height: reqH, FPS: fpsVal, Quality: qualVal})
	}

	camSelect := widget.NewSelect(nil, func(label string) {
		for _, dev := range devices {
			opt := fmt.Sprintf("%s [%s]", dev.Name, dev.Status)
			if opt == label {
				selectedID = dev.ID
				caps := strings.Join(dev.Capabilities, ", ")
				if caps == "" {
					caps = "Standard video"
				}
				deviceInfo.SetText(fmt.Sprintf("%s, Status: %s, Capabilities: %s", dev.Name, dev.Status, caps))
				if streaming {
					sendStart()
				}
				return
			}
		}
	})

	resSelect := widget.NewSelect([]string{"1920x1080 (1080p)", "1280x720 (720p)", "640x480 (480p)", "352x288 (Low)"}, func(val string) {
		switch {
		case strings.HasPrefix(val, "1920"):
			reqW, reqH = 1920, 1080
		case strings.HasPrefix(val, "640"):
			reqW, reqH = 640, 480
		case strings.HasPrefix(val, "352"):
			reqW, reqH = 352, 288
		default:
			reqW, reqH = 1280, 720
		}
		if streaming && selectedID != "" {
			sendStart()
		}
	})
	resSelect.SetSelected("1280x720 (720p)")

	fpsSelect := widget.NewSelect([]string{"5 FPS", "10 FPS", "15 FPS", "24 FPS", "30 FPS", "60 FPS"}, func(val string) {
		if n, err := strconv.Atoi(strings.TrimSuffix(val, " FPS")); err == nil {
			fpsVal = n
			if streaming && selectedID != "" {
				sendStart()
			}
		}
	})
	fpsSelect.SetSelected("30 FPS")

	qualSelect := widget.NewSelect([]string{"50%", "75%", "90%"}, func(val string) {
		if n, err := strconv.Atoi(strings.TrimSuffix(val, "%")); err == nil {
			qualVal = n
			if streaming && selectedID != "" {
				sendStart()
			}
		}
	})
	qualSelect.SetSelected("75%")

	var toggleBtn *widget.Button
	toggleBtn = ui.Primary("Start preview", theme.MediaPlayIcon(), func() {
		if streaming {
			streaming = false
			send(protocol.CameraFrame{Kind: "stop"})
			toggleBtn.SetText("Start preview")
			toggleBtn.SetIcon(theme.MediaPlayIcon())
			status.SetText("Preview stopped")
			return
		}
		if selectedID == "" && len(devices) > 0 {
			selectedID = devices[0].ID
		}
		if selectedID == "" {
			status.SetText("No camera device available")
			return
		}
		streaming = true
		toggleBtn.SetText("Stop preview")
		toggleBtn.SetIcon(theme.MediaStopIcon())
		status.SetText("Starting camera…")
		sendStart()
	})

	takeSnapshot := func() (string, error) {
		mu.Lock()
		im := latestImg
		mu.Unlock()
		return saveCameraSnapshot(d.Host, im, notifySave)
	}

	shotBtn := widget.NewButtonWithIcon("Photo", theme.DocumentSaveIcon(), func() {
		_, _ = takeSnapshot()
	})

	folderBtn := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		adminplatform.OpenRecordingsFolder(adminmedia.RecordingsDirDisplay(d.Host))
	})

	var rotateBtn *widget.Button
	rotateBtn = widget.NewButtonWithIcon("0°", theme.MediaReplayIcon(), func() {
		mu.Lock()
		rotAngle = (rotAngle + 90) % 360
		ang := rotAngle
		im := latestImg
		mu.Unlock()
		rotateBtn.SetText(fmt.Sprintf("%d°", ang))
		if im != nil {
			preview.Image = rotateImage(im, ang)
			preview.Refresh()
		}
	})

	refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
		send(protocol.CameraFrame{Kind: "list"})
	})

	toolbar := container.NewVBox(
		container.NewHScroll(container.NewHBox(camSelect, resSelect, fpsSelect, qualSelect, toggleBtn, rotateBtn, shotBtn, recBtn, folderBtn, refreshBtn)),
		deviceInfo,
	)

	go func() {
		reconnects := 0
		for !scope.Closed() {
			stream, err := b.API.OpenSession(d.ID, "camera")
			if err != nil {
				scope.Update(func() { status.SetText("Reconnecting… (" + err.Error() + ")") })
				select {
				case <-scope.Done:
					return
				case <-time.After(2 * time.Second):
					continue
				}
			}
			mu.Lock()
			activeStream = stream
			mu.Unlock()
			releasePriority := client.InteractiveStream()
			unregister := scope.Add(func() { stream.Close() })
			routeLabel := stream.RouteLabel()
			scope.Update(func() {
				status.SetText("Connected, " + routeLabel + ", Ready")
				if streaming && selectedID != "" {
					sendStart()
				}
			})
			v := &adminmedia.VideoPreview{Scope: scope, Since: time.Now(), Reconnects: reconnects, Route: routeLabel, Show: func(im image.Image, msg string) {
				if !streaming {
					return
				}
				if im != nil {
					mu.Lock()
					latestImg = im
					ang := rotAngle
					mu.Unlock()
					if autoRecord.Load() && !rec.Active() {
						startRec()
					}
					if rec.Active() {
						rec.WriteImage(im)
					}
					preview.Image = rotateImage(im, ang)
					preview.Refresh()
				} else {
					status.SetText(msg)
				}
			}}
			for !scope.Closed() {
				var f protocol.CameraFrame
				m, binary, err := stream.ReadMediaOrJSON(&f)
				if err != nil {
					break
				}
				if binary || f.Kind == "frame" {
					if !binary {
						m = client.MediaFrame{Format: "jpeg", Width: f.Width, Height: f.Height, Data: f.Data}
					}
					if err := v.Submit(m); err != nil {
						break
					}
					if binary {
						queueAck(stream, m.Seq)
					}
					continue
				}
				switch f.Kind {
				case "list":
					scope.Update(func() {
						devices = f.Devices
						opts := make([]string, 0, len(devices))
						cur := ""
						for _, dev := range devices {
							opt := fmt.Sprintf("%s [%s]", dev.Name, dev.Status)
							opts = append(opts, opt)
							if dev.ID == selectedID {
								cur = opt
							}
						}

						camSelect.Options = opts
						if cur != "" && camSelect.Selected == cur {
							return
						}
						if cur != "" {
							camSelect.SetSelected(cur)
						} else if len(opts) > 0 {
							camSelect.SetSelected(opts[0])
						} else {
							deviceInfo.SetText("No cameras detected on this device")
						}
					})
				case "notice":
					scope.Update(func() {
						if f.Notice != "" {
							status.SetText(f.Notice)
						}
					})
				case "error":
					scope.Update(func() {
						streaming = false
						toggleBtn.SetText("Start preview")
						toggleBtn.SetIcon(theme.MediaPlayIcon())
						status.SetText("Camera error: " + f.Error)
					})
				}
			}
			releasePriority()
			unregister()
			stream.Close()
			mu.Lock()
			if activeStream == stream {
				activeStream = nil
			}
			mu.Unlock()
			if !scope.Closed() {
				transport.Global.RecordReconnect()
				reconnects++
				scope.Update(func() { status.SetText("Disconnected. Reconnecting…") })
				select {
				case <-scope.Done:
					return
				case <-time.After(2 * time.Second):
				}
			}
		}
	}()

	ctrl := &mediaViewControl{
		setAutoRecord: func(on bool) {
			autoRecord.Store(on)
			if on {
				startRec()
			} else {
				stopRec()
			}
		},
		snapshot:    takeSnapshot,
		isRecording: rec.Active,
	}
	return state.SessionView{
		Scope:   scope,
		Content: container.NewBorder(toolbar, container.NewHScroll(status), nil, nil, container.NewStack(preview)),
	}, ctrl
}
