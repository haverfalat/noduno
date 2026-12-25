//go:build windows

package camera

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"noduno/internal/agent/ipc"
	"noduno/pkg/media/codec"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"noduno/pkg/protocol"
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
		r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
		if r == 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func List() []protocol.CameraDevice {
	classPaths := []string{
		`SYSTEM\CurrentControlSet\Control\Class\{ca3e7ab9-b4c3-4ae6-8251-579ef933890f}`,
		`SYSTEM\CurrentControlSet\Control\Class\{6bdd1fc6-810f-11d0-bec7-08002be2092f}`,
	}
	seen := map[string]bool{}
	var res []protocol.CameraDevice
	for _, clsPath := range classPaths {
		cls, err := registry.OpenKey(registry.LOCAL_MACHINE, clsPath, registry.READ)
		if err != nil {
			continue
		}
		subs, _ := cls.ReadSubKeyNames(-1)
		_ = cls.Close()
		for _, sub := range subs {
			if len(sub) != 4 {
				continue
			}
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, clsPath+`\`+sub, registry.READ)
			if err != nil {
				continue
			}
			name, _, _ := k.GetStringValue("FriendlyName")
			if name == "" {
				name, _, _ = k.GetStringValue("DriverDesc")
			}
			devID, _, _ := k.GetStringValue("MatchingDeviceId")
			_ = k.Close()
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			if devID == "" {
				devID = fmt.Sprintf("cam-%d", len(res))
			}
			res = append(res, protocol.CameraDevice{
				ID:           devID,
				Name:         name,
				Status:       "available",
				Capabilities: []string{"640x480", "1280x720", "1920x1080", "30fps", "MediaFoundation"},
			})
		}
	}
	return res
}
func streamCamera(deviceID string, reqW, reqH, fps int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	name := deviceID
	camIdx := 0
	for i, d := range List() {
		if d.ID == deviceID {
			name = d.Name
			camIdx = i
			break
		}
	}

	if !ipc.IsSession0() {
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

	defer ipc.Call(ipc.Request{Op: "cam.stop", Display: camIdx}, 2*time.Second)
	targetFPS := max(1, min(fps, 30))
	tick := time.NewTicker(time.Second / time.Duration(targetFPS))
	defer tick.Stop()
	var lastSeq uint64
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
			resp, err := ipc.Call(ipc.Request{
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
	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("noduno-cam-%d.bmp", os.Getpid()))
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
	if err := codec.EncodeJPEG(&out, img, quality); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), img.Bounds().Dx(), img.Bounds().Dy(), nil
}

func streamCameraFFmpeg(name string, reqW, reqH, fps, quality int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	sizeArg := fmt.Sprintf("%dx%d", reqW, reqH)
	fpsArg := fmt.Sprintf("%d", max(1, min(fps, 30)))
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "dshow", "-framerate", fpsArg, "-video_size", sizeArg, "-i", "video="+name, "-f", "mjpeg", "-q:v", fmt.Sprint(max(2, (105-quality)/5)), "pipe:1")
	return cameraPipe(cmd, reqW, reqH, stop, onFrame)
}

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
			dstRow[di+0] = srcRow[si+2]
			dstRow[di+1] = srcRow[si+1]
			dstRow[di+2] = srcRow[si+0]
			dstRow[di+3] = 255
		}
	}
	return img, nil
}

func notifyCameraActive(_ string, active bool) {}
