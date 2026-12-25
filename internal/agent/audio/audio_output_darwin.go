//go:build darwin && cgo

package audio

import (
	"fmt"

	mediaaudio "noduno/pkg/media/audio"
)

func macPlaybackAvailable() bool { return mediaaudio.MacPlaybackAvailable() }

func captureOutputPCM(deviceID string, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if deviceID != "" && deviceID != "all" {
		_, devices := outputs()
		if _, ok := devices[deviceID]; !ok {
			return fmt.Errorf("playback output is unavailable")
		}
	}
	return mediaaudio.CaptureMacPlayback(deviceID, sampleRate, latencyMS, stop, onPCM)
}
