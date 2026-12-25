//go:build darwin && cgo

package media

import (
	"strings"

	adminplatform "noduno/internal/admin/platform"
	mediaaudio "noduno/pkg/media/audio"
)

func ListLocalMics() []LocalMicDevice {
	return mediaaudio.ListMacDevices(true)
}

func CaptureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if !strings.HasPrefix(deviceID, "out:") {
		adminplatform.EnsureInstalledMacPlist()
		if err := mediaaudio.CheckMacMicAuth("Noduno Admin", true); err != nil {
			return err
		}
	}
	return mediaaudio.CaptureMacMic(deviceID, sampleRate, latencyMs, stop, onPCM)
}
