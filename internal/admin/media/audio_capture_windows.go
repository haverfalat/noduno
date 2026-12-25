//go:build windows

package media

import mediaaudio "noduno/pkg/media/audio"

func ListLocalMics() []LocalMicDevice {
	return append(mediaaudio.ListWinInputs(), mediaaudio.ListWinOutputs()...)
}

func CaptureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	return mediaaudio.CaptureWinMic(deviceID, sampleRate, latencyMs, stop, onPCM)
}
