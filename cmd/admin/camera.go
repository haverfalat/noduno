package main

import (
	"fmt"
	"image"
	"noduno/internal/transport"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func (b *dashboard) cameraView(d protocol.Device) sessionView {
	scope := newScope()
	preview := canvas.NewImageFromImage(nil)
	preview.FillMode = canvas.ImageFillContain
	preview.ScaleMode = canvas.ImageScaleFastest

	status := widget.NewLabel("Connecting to camera service…")
	notice := widget.NewLabel("Authorized institutional access, Device user is notified when camera is active.")
	notice.Importance = widget.WarningImportance
	deviceInfo := widget.NewLabel("No camera selected")

	var mu sync.Mutex
	var activeStream *client.Stream
	var devices []protocol.CameraDevice
	selectedID := ""
	streaming := false
	fpsVal := 30
	reqW, reqH := 1280, 720
	qualVal := 75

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

	refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
		send(protocol.CameraFrame{Kind: "list"})
	})

	toolbar := container.NewVBox(
		notice,
		container.NewHScroll(container.NewHBox(camSelect, resSelect, fpsSelect, qualSelect, toggleBtn, refreshBtn, layout.NewSpacer())),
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
					preview.Image = im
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
					scope.update(func() { notice.SetText(f.Notice) })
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

	return sessionView{
		scope:   scope,
		content: container.NewBorder(toolbar, container.NewHScroll(status), nil, nil, container.NewStack(preview)),
	}
}
