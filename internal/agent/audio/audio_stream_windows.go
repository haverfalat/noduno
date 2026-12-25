//go:build windows

package audio

import mediaaudio "noduno/pkg/media/audio"

func captureAudioPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	return mediaaudio.CaptureWinMic(deviceID, sampleRate, latencyMs, stop, onPCM)
}

func captureOutputPCM(deviceID string, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	return mediaaudio.CaptureWinOutput(deviceID, sampleRate, latencyMS, stop, onPCM)
}
