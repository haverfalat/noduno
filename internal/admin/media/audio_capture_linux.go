//go:build linux

package media

import mediaaudio "noduno/pkg/media/audio"

func ListLocalMics() []LocalMicDevice {
	return mediaaudio.ListLinuxSources()
}

func CaptureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	return mediaaudio.CaptureLinuxPCM(deviceID, sampleRate, latencyMs, stop, onPCM)
}
