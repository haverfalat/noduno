//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"noduno/internal/protocol"
)

var (
	avicap32                    = windows.NewLazySystemDLL("avicap32.dll")
	procCapCreateCaptureWindowW = avicap32.NewProc("capCreateCaptureWindowW")
	procSendMessageW            = user32.NewProc("SendMessageW")
	procPeekMessageW            = user32.NewProc("PeekMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
)

const (
	wmUser               = 0x0400
	wmCapDriverConnect   = wmUser + 10
	wmCapDriverDisconn   = wmUser + 11
	wmCapFileSaveDIBW    = wmUser + 25
	wmCapSetPreview      = wmUser + 50
	wmCapSetPreviewRate  = wmUser + 52
	wmCapGrabFrame       = wmUser + 60
	wmCapGrabFrameNoStop = wmUser + 61
)

type winMSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

func pumpWinMessages() {
	var msg winMSG
	for i := 0; i < 32; i++ {
		r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) // PM_REMOVE = 1
		if r == 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func bgraToRGBA(w, h int, bgra []byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := min(len(bgra), len(img.Pix))
	copy(img.Pix[:n], bgra[:n])
	return img
}

func listCameras() []protocol.CameraDevice {
	out, err := runPowerShellUTF8("Get-CimInstance Win32_PnPEntity | Where-Object {$_.PNPClass -eq 'Camera' -or $_.PNPClass -eq 'Image'} | Select-Object Name,DeviceID,Status | ConvertTo-Json -Compress")
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		return nil
	}
	type pnp struct {
		Name, DeviceID, Status string
	}
	var items []pnp
	trimmed := strings.TrimSpace(string(out))
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &items)
	} else {
		var single pnp
		if json.Unmarshal([]byte(trimmed), &single) == nil && single.DeviceID != "" {
			items = append(items, single)
		}
	}
	res := make([]protocol.CameraDevice, 0, len(items))
	for _, it := range items {
		status := "available"
		if strings.ToLower(it.Status) != "ok" {
			status = "disconnected"
		}
		res = append(res, protocol.CameraDevice{
			ID:           it.DeviceID,
			Name:         it.Name,
			Status:       status,
			Capabilities: []string{"640x480", "1280x720", "1920x1080", "30fps", "MediaFoundation"},
		})
	}
	return res
}

func streamCamera(deviceID string, reqW, reqH, fps int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	name := deviceID
	camIdx := 0
	for i, d := range listCameras() {
		if d.ID == deviceID {
			name = d.Name
			camIdx = i
			break
		}
	}

	// Interactive session path: prefer native Windows Media Foundation continuous 30 FPS streaming
	// (keeps camera open continuously with steady LED and zero PowerShell spawning).
	if !isSession0() {
		if err := streamCameraMF(camIdx, reqW, reqH, quality, stop, func(w, h int, jpg []byte) bool {
			return onFrame(w, h, jpg, true)
		}); err == nil {
			return nil
		}
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			if err := streamCameraFFmpeg(name, reqW, reqH, fps, quality(), stop, onFrame); err == nil {
				return nil
			}
		}
		if err := withAVICap(camIdx, func(hwnd uintptr) error {
			tick := time.NewTicker(time.Second / time.Duration(max(1, min(fps, 30))))
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return nil
				case <-tick.C:
					jpg, w, h, err := grabAVICap(hwnd, quality())
					if err != nil {
						return err
					}
					if !onFrame(w, h, jpg, true) {
						return nil
					}
				}
			}
		}); err == nil {
			return nil
		}
		return fmt.Errorf("camera unavailable or currently in use by another application")
	}

	// Session 0 path: stream frames from the persistent Media Foundation producer in the interactive user helper.
	defer sessionHelperCall(ipcRequest{Op: "cam.stop", Display: camIdx}, 2*time.Second)
	targetFPS := max(1, min(fps, 30))
	tick := time.NewTicker(time.Second / time.Duration(targetFPS))
	defer tick.Stop()
	var lastSeq uint64
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			resp, err := sessionHelperCall(ipcRequest{
				Op:          "cam.frame",
				BinaryMedia: true,
				Display:     camIdx,
				ReqW:        reqW,
				ReqH:        reqH,
				FPS:         targetFPS,
				Quality:     quality(),
				LastHash:    lastSeq,
			}, 8*time.Second)
			if err != nil {
				return err
			}
			if resp.Error != "" {
				return fmt.Errorf("%s", resp.Error)
			}
			if resp.Unchanged {
				continue
			}
			if resp.Hash != 0 {
				lastSeq = resp.Hash
			}
			if len(resp.JPEG) > 0 && !onFrame(resp.Width, resp.Height, resp.JPEG, true) {
				return nil
			}
		}
	}
}

func withAVICap(camIdx int, run func(uintptr) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	title, _ := windows.UTF16PtrFromString("NodunoCam")
	const wsPopup = 0x80000000
	hwnd, _, _ := procCapCreateCaptureWindowW.Call(uintptr(unsafe.Pointer(title)), wsPopup, 0, 0, 640, 480, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("avicap32: failed to create capture window")
	}
	defer procDestroyWindow.Call(hwnd)

	connected, _, _ := procSendMessageW.Call(hwnd, wmCapDriverConnect, uintptr(camIdx), 0)
	if connected == 0 && camIdx != 0 {
		connected, _, _ = procSendMessageW.Call(hwnd, wmCapDriverConnect, 0, 0)
	}
	if connected == 0 {
		return fmt.Errorf("no Windows webcam driver available or camera is in use")
	}
	defer procSendMessageW.Call(hwnd, wmCapDriverDisconn, 0, 0)

	procSendMessageW.Call(hwnd, wmCapSetPreviewRate, 66, 0)
	procSendMessageW.Call(hwnd, wmCapSetPreview, 1, 0)
	for i := 0; i < 6; i++ {
		pumpWinMessages()
		time.Sleep(40 * time.Millisecond)
	}

	return run(hwnd)
}

func grabAVICap(hwnd uintptr, quality int) ([]byte, int, int, error) {
	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("noduno-cam-%d.bmp", time.Now().UnixNano()))
	defer os.Remove(tmpFile)
	pFile, _ := windows.UTF16PtrFromString(tmpFile)

	grabbed, _, _ := procSendMessageW.Call(hwnd, wmCapGrabFrameNoStop, 0, 0)
	if grabbed == 0 {
		grabbed, _, _ = procSendMessageW.Call(hwnd, wmCapGrabFrame, 0, 0)
	}
	pumpWinMessages()
	saved, _, _ := procSendMessageW.Call(hwnd, wmCapFileSaveDIBW, 0, uintptr(unsafe.Pointer(pFile)))
	if grabbed == 0 || saved == 0 {
		return nil, 0, 0, fmt.Errorf("avicap32 frame grab failed")
	}
	bmpData, err := os.ReadFile(tmpFile)
	if err != nil {
		return nil, 0, 0, err
	}
	img, err := decodeSimpleBMP(bmpData)
	if err != nil {
		return nil, 0, 0, err
	}
	var out bytes.Buffer
	if quality <= 0 || quality > 100 {
		quality = 72
	}
	if err := encodeFastJPEG(&out, img, quality); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), img.Bounds().Dx(), img.Bounds().Dy(), nil
}

// cameraWindow keeps a persistent Windows Media Foundation IMFSourceReader open across
// preview requests (steady camera LED, 30 FPS continuous capture, zero PowerShell spawning)
// and automatically shuts down after 3 idle seconds if the worker disconnects without cam.stop.
type cameraWindow struct {
	index          int
	reqW, reqH     int
	quality        atomic.Int32
	lastPollNS     atomic.Int64
	mu             sync.Mutex
	latest         ipcResponse
	seq            uint64
	errMsg         string
	frameReady     chan struct{}
	stop, finished chan struct{}
	stopOnce       sync.Once
}

func (c *cameraWindow) close() {
	if c != nil {
		c.stopOnce.Do(func() { close(c.stop) })
		<-c.finished
	}
}

func openCameraWindow(index, reqW, reqH, initialQuality int) *cameraWindow {
	if reqW <= 0 || reqH <= 0 {
		reqW, reqH = 1280, 720
	}
	if initialQuality <= 0 || initialQuality > 100 {
		initialQuality = 75
	}
	c := &cameraWindow{
		index:      index,
		reqW:       reqW,
		reqH:       reqH,
		frameReady: make(chan struct{}, 1),
		stop:       make(chan struct{}),
		finished:   make(chan struct{}),
	}
	c.quality.Store(int32(initialQuality))
	c.lastPollNS.Store(time.Now().UnixNano())

	// Idle watchdog: release camera automatically if Session 0 stops polling for >3.5s.
	go func() {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-c.finished:
				return
			case <-tick.C:
				if time.Since(time.Unix(0, c.lastPollNS.Load())) > 3500*time.Millisecond {
					c.stopOnce.Do(func() { close(c.stop) })
					return
				}
			}
		}
	}()

	go func() {
		defer close(c.finished)
		publish := func(w, h int, jpg []byte) bool {
			c.mu.Lock()
			c.seq++
			c.latest = ipcResponse{JPEG: jpg, Width: w, Height: h, Hash: c.seq, OK: true}
			c.mu.Unlock()
			select {
			case c.frameReady <- struct{}{}:
			default:
			}
			select {
			case <-c.stop:
				return false
			default:
				return true
			}
		}

		err := streamCameraMF(index, reqW, reqH, func() int { return int(c.quality.Load()) }, c.stop, publish)
		if err == nil {
			return
		}
		// Fallback to persistent AVICap window only if Media Foundation fails (never single-shot PowerShell!).
		aviErr := withAVICap(index, func(hwnd uintptr) error {
			tick := time.NewTicker(40 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-c.stop:
					return nil
				case <-tick.C:
					jpg, w, h, gErr := grabAVICap(hwnd, int(c.quality.Load()))
					if gErr != nil {
						return gErr
					}
					if !publish(w, h, jpg) {
						return nil
					}
				}
			}
		})
		if aviErr != nil {
			c.mu.Lock()
			c.errMsg = err.Error()
			c.mu.Unlock()
			select {
			case c.frameReady <- struct{}{}:
			default:
			}
		}
	}()
	return c
}

func (c *cameraWindow) frame(q int, lastSeq uint64) (ipcResponse, bool) {
	if q > 0 && q <= 100 {
		c.quality.Store(int32(q))
	}
	c.lastPollNS.Store(time.Now().UnixNano())

	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	for {
		c.mu.Lock()
		cur := c.latest
		errMsg := c.errMsg
		c.mu.Unlock()
		if cur.OK && len(cur.JPEG) > 0 {
			if lastSeq != 0 && cur.Hash == lastSeq {
				// Wait up to 45ms for the next fresh camera frame before returning Unchanged.
				select {
				case <-c.frameReady:
					c.mu.Lock()
					cur = c.latest
					c.mu.Unlock()
					if cur.Hash != lastSeq && len(cur.JPEG) > 0 {
						return cur, true
					}
				case <-time.After(45 * time.Millisecond):
				case <-c.finished:
				}
				if cur.Hash == lastSeq {
					return ipcResponse{OK: true, Unchanged: true, Hash: cur.Hash}, true
				}
			}
			return cur, true
		}
		if errMsg != "" {
			return ipcResponse{Error: errMsg}, false
		}
		select {
		case <-c.frameReady:
		case <-c.finished:
			c.mu.Lock()
			e := c.errMsg
			c.mu.Unlock()
			if e == "" {
				e = "camera stream closed"
			}
			return ipcResponse{Error: e}, false
		case <-deadline.C:
			return ipcResponse{Error: "timed out waiting for Windows camera frame"}, false
		}
	}
}

func streamCameraFFmpeg(name string, reqW, reqH, fps, quality int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	sizeArg := fmt.Sprintf("%dx%d", reqW, reqH)
	fpsArg := fmt.Sprintf("%d", max(1, min(fps, 30)))
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "dshow", "-framerate", fpsArg, "-video_size", sizeArg, "-i", "video="+name, "-f", "mjpeg", "-q:v", fmt.Sprint(max(2, (105-quality)/5)), "pipe:1")
	return cameraPipe(cmd, reqW, reqH, stop, onFrame)
}

// decodeSimpleBMP decodes uncompressed 24-bit or 32-bit Windows DIB/BMP files into *image.RGBA.
func decodeSimpleBMP(b []byte) (*image.RGBA, error) {
	if len(b) < 54 || b[0] != 'B' || b[1] != 'M' {
		return nil, fmt.Errorf("invalid BMP header")
	}
	off := int(binary.LittleEndian.Uint32(b[10:14]))
	w := int(int32(binary.LittleEndian.Uint32(b[18:22])))
	hRaw := int(int32(binary.LittleEndian.Uint32(b[22:26])))
	bpp := int(binary.LittleEndian.Uint16(b[28:30]))
	topDown := hRaw < 0
	h := hRaw
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 || (bpp != 24 && bpp != 32) {
		return nil, fmt.Errorf("unsupported BMP format (%dx%d %dbpp)", w, h, bpp)
	}
	bytesPerPx := bpp / 8
	rowStride := ((w*bytesPerPx + 3) / 4) * 4
	if off+rowStride*h > len(b) {
		return nil, fmt.Errorf("truncated BMP pixel data")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcY := h - 1 - y
		if topDown {
			srcY = y
		}
		srcRow := b[off+srcY*rowStride:]
		dstRow := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			si := x * bytesPerPx
			di := x * 4
			dstRow[di+0] = srcRow[si+2] // R
			dstRow[di+1] = srcRow[si+1] // G
			dstRow[di+2] = srcRow[si+0] // B
			dstRow[di+3] = 255          // A
		}
	}
	return img, nil
}

func notifyCameraActive(_ string, active bool) {}
