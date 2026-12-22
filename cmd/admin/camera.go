package main

import (
	"fmt"
	"image"
	"noduno/internal/transport"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func (b *dashboard) cameraView(d protocol.Device) sessionView {
	sv, _ := b.cameraViewWithControl(d, nil)
	return sv
}

func (b *dashboard) cameraViewWithControl(d protocol.Device, onSave func(string)) (sessionView, *mediaViewControl) {
	scope := newScope()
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
	rec := newVideoSegmentRecorder(d.Host, "camera", 15)
	var autoRecord atomic.Bool
	var recBtn *widget.Button
	notifySave := func(msg string) {
		scope.update(func() { status.SetText(msg) })
		if onSave != nil {
			onSave(msg)
		}
	}
	updateRecBtn := func(active bool) {
		scope.update(func() {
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
		rec.Start(min(fpsVal, 30))
		updateRecBtn(true)
		notifySave("Recording camera to " + recordingsDirDisplay(d.Host))
	}
	scope.add(stopRec)

	type control struct {
		stream *client.Stream
		frame  protocol.CameraFrame
	}
	controls := make(chan control, 16)
	ackCh := make(chan *client.Stream, 1)
	var pendingAckSeq atomic.Uint64
	go func() {
		for {
			select {
			case <-scope.done:
				return
			case c := <-controls:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
				continue
			default:
			}
			select {
			case <-scope.done:
				return
			case c := <-controls:
				if c.stream.WriteJSONTimeout(c.frame, 5*time.Second) != nil {
					c.stream.Close()
				}
			case st := <-ackCh:
				seq := pendingAckSeq.Load()
				if seq > 0 && st != nil {
					if st.WriteJSONTimeout(protocol.CameraFrame{Kind: "ack", Seq: seq}, 5*time.Second) != nil {
						st.Close()
					}
				}
			}
		}
	}()
	queueAck := func(st *client.Stream, seq uint64) {
		if seq == 0 || st == nil {
			return
		}
		pendingAckSeq.Store(seq)
		select {
		case ackCh <- st:
		default:
		}
	}
	send := func(f protocol.CameraFrame) {
		mu.Lock()
		st := activeStream
		mu.Unlock()
		if st != nil {
			select {
			case controls <- control{st, f}:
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
	toggleBtn = primary("Start preview", theme.MediaPlayIcon(), func() {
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
		path, err := saveSnapshotImage(d.Host, "camera", im)
		if err != nil {
			notifySave("Camera snapshot failed: " + err.Error())
			return "", err
		}
		notifySave("Saved camera photo: " + filepath.Base(path))
		return path, nil
	}

	shotBtn := widget.NewButtonWithIcon("Photo", theme.DocumentSaveIcon(), func() {
		_, _ = takeSnapshot()
	})

	recBtn = widget.NewButtonWithIcon("Record", theme.MediaRecordIcon(), func() {
		if rec.Active() {
			stopRec()
		} else {
			startRec()
		}
	})

	folderBtn := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		openRecordingsFolder(recordingsDirDisplay(d.Host))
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
		for !scope.closed() {
			stream, err := b.api.OpenSession(d.ID, "camera")
			if err != nil {
				scope.update(func() { status.SetText("Reconnecting… (" + err.Error() + ")") })
				select {
				case <-scope.done:
					return
				case <-time.After(2 * time.Second):
					continue
				}
			}
			mu.Lock()
			activeStream = stream
			mu.Unlock()
			releasePriority := client.InteractiveStream()
			unregister := scope.add(func() { stream.Close() })
			routeLabel := stream.RouteLabel()
			scope.update(func() {
				status.SetText("Connected, " + routeLabel + ", Ready")
				if streaming && selectedID != "" {
					sendStart()
				}
			})
			v := &videoPreview{scope: scope, since: time.Now(), reconnects: reconnects, route: routeLabel, show: func(im image.Image, msg string) {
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
			for !scope.closed() {
				var f protocol.CameraFrame
				m, binary, err := stream.ReadMediaOrJSON(&f)
				if err != nil {
					break
				}
				if binary || f.Kind == "frame" {
					if !binary {
						m = client.MediaFrame{Format: "jpeg", Width: f.Width, Height: f.Height, Data: f.Data}
					}
					if err := v.submit(m); err != nil {
						break
					}
					if binary {
						queueAck(stream, m.Seq)
					}
					continue
				}
				switch f.Kind {
				case "list":
					scope.update(func() {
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
					scope.update(func() {
						if f.Notice != "" {
							status.SetText(f.Notice)
						}
					})
				case "error":
					scope.update(func() {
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
			if !scope.closed() {
				transport.Global.RecordReconnect()
				reconnects++
				scope.update(func() { status.SetText("Disconnected. Reconnecting…") })
				select {
				case <-scope.done:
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
	return sessionView{
		scope:   scope,
		content: container.NewBorder(toolbar, container.NewHScroll(status), nil, nil, container.NewStack(preview)),
	}, ctrl
}

func rotateImage(src image.Image, angle int) image.Image {
	if src == nil || angle%360 == 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	switch angle % 360 {
	case 90:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 180:
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 270:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}
