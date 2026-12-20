//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package main

import (
	"fmt"
	"image"
	"noduno/internal/protocol"
)

func bgraToRGBA(w, h int, _ []byte) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, w, h)) }
func listCameras() []protocol.CameraDevice      { return nil }
func streamCamera(string, int, int, int, func() int, <-chan struct{}, func(int, int, []byte, bool) bool) error {
	return fmt.Errorf("camera unsupported on this platform")
}
func notifyCameraActive(string, bool) {}
