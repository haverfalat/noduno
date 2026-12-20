package main

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"sync"
	"time"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativeCamera(conn *client.Stream) {
	var writeMu sync.Mutex
	send := func(f protocol.CameraFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(f)
	}

	devices := listCameras()
	if err := send(protocol.CameraFrame{Kind: "list", Devices: devices}); err != nil {
		return
	}

	var stopCap func()
	var flow *mediaFlow
	var sequence uint64
	stopActive := func() {
		if stopCap != nil {
			stopCap()
			stopCap = nil
			sequence = flow.seq
			flow = nil
		}
	}
	defer stopActive()

	for {
		var frame protocol.CameraFrame
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		switch frame.Kind {
		case "ack":
			if flow != nil && frame.Seq > flow.ack.Load() {
				flow.ack.Store(frame.Seq)
			}
		case "list":
			_ = send(protocol.CameraFrame{Kind: "list", Devices: listCameras()})
		case "stop":
			stopActive()
		case "start":
			stopActive()
			devID := frame.Device
			if devID == "" {
				devs := listCameras()
				if len(devs) == 0 {
					_ = send(protocol.CameraFrame{Kind: "error", Error: "no camera devices found"})
					continue
				}
				devID = devs[0].ID
			}
			fps := max(1, min(frame.FPS, 60))
			if frame.FPS == 0 {
				fps = 15
			}
			quality := max(15, min(frame.Quality, 95))
			if frame.Quality == 0 {
				quality = 75
			}
			reqW, reqH := frame.Width, frame.Height
			if reqW <= 0 || reqH <= 0 {
				reqW, reqH = 1280, 720
			}
			if reqW > 4096 || reqH > 2160 {
				_ = send(protocol.CameraFrame{Kind: "error", Error: "unsupported camera resolution"})
				continue
			}
			notifyCameraActive(devID, true)
			_ = send(protocol.CameraFrame{
				Kind:   "notice",
				Device: devID,
				Notice: "Institutional camera session active",
			})

			done := make(chan struct{})
			finished := make(chan struct{})
			flow = &mediaFlow{seq: sequence, direct: conn.IsDirect()}
			flow.ack.Store(sequence)
			stopCap = func() { close(done); <-finished; notifyCameraActive(devID, false) }
			go func(flow *mediaFlow, binary bool) {
				defer close(finished)
				defer client.InteractiveStream()()
				var buf bytes.Buffer
				last := time.Now()
				callback := func(w, h int, data []byte, isJPEG bool) bool {
					select {
					case <-done:
						return false
					default:
					}
					now := time.Now()
					// Native capture callbacks already pace acquisition.
					if !flow.ready(now, fps, binary) {
						last = now
						return true
					}
					payload := data
					if !isJPEG {
						img := bgraToRGBA(w, h, data)
						buf.Reset()
						if jpeg.Encode(&buf, img, &jpeg.Options{Quality: max(min(quality, 35), quality-flow.level*8)}) != nil {
							return false
						}
						payload = buf.Bytes()
					}
					var err error
					if binary {
						m := client.MediaFrame{Format: "jpeg", Width: w, Height: h, Data: payload, Seq: flow.advance(len(payload)), Started: last.UnixMicro(), CaptureUS: uint32(now.Sub(last).Microseconds()), EncodeUS: uint32(time.Since(now).Microseconds()), Dropped: flow.dropped}
						writeMu.Lock()
						conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
						err = conn.WriteMediaFrame(m)
						writeMu.Unlock()
					} else {
						err = send(protocol.CameraFrame{Kind: "frame", Device: devID, Width: w, Height: h, Format: "jpeg", Data: payload})
					}
					last = time.Now()
					if err != nil {
						conn.Close()
						return false
					}
					return true
				}
				for attempt := 0; attempt < 3; attempt++ {
					last = time.Now()
					err := streamCamera(devID, reqW, reqH, fps, func() int { return max(min(quality, 35), quality-flow.level*8) }, done, callback)
					select {
					case <-done:
						return
					default:
					}
					if err == nil {
						err = fmt.Errorf("camera stream ended")
					}
					if attempt == 2 {
						_ = send(protocol.CameraFrame{Kind: "error", Device: devID, Error: err.Error()})
						return
					}
					select {
					case <-done:
						return
					case <-time.After(time.Second):
					}
				}
			}(flow, frame.MediaV2)
		}
	}
}
