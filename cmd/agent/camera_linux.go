//go:build linux

package main

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"noduno/internal/protocol"
)

func bgraToRGBA(w, h int, bgra []byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := min(len(bgra), len(img.Pix))
	copy(img.Pix[:n], bgra[:n])
	return img
}

func listCameras() []protocol.CameraDevice {
	devs, _ := filepath.Glob("/dev/video*")
	var out []protocol.CameraDevice
	for _, dev := range devs {
		base := filepath.Base(dev)
		nameBytes, _ := os.ReadFile("/sys/class/video4linux/" + base + "/name")
		name := strings.TrimSpace(string(nameBytes))
		if name == "" {
			name = base
		}
		status := "available"
		if f, err := os.OpenFile(dev, os.O_RDONLY, 0); err != nil {
			status = "busy"
		} else {
			f.Close()
		}
		out = append(out, protocol.CameraDevice{
			ID:           dev,
			Name:         name,
			Status:       status,
			Capabilities: []string{"640x480", "V4L2"},
		})
	}
	return out
}

func streamCamera(deviceID string, reqW, reqH, fps int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	// Try zero-dependency pure-Go V4L2 capture first; fall back to ffmpeg if needed.
	if err := streamCameraV4L2(deviceID, reqW, reqH, fps, quality, stop, onFrame); err == nil {
		return nil
	}
	sizeArg := fmt.Sprintf("%dx%d", reqW, reqH)
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "v4l2", "-video_size", sizeArg, "-i", deviceID, "-r", fmt.Sprint(fps), "-f", "mjpeg", "-q:v", fmt.Sprint(max(2, (105-quality())/5)), "pipe:1")
	return cameraPipe(cmd, reqW, reqH, stop, onFrame)
}

func notifyCameraActive(_ string, active bool) {
	msg := "Institutional camera session ended."
	if active {
		msg = "An authorized administrator started a camera preview."
	}
	_ = exec.Command("notify-send", "Noduno", msg).Start()
}
