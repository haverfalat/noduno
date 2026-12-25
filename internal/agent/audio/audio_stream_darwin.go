//go:build darwin && cgo

package audio

import mediaaudio "noduno/pkg/media/audio"

func captureAudioPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if err := mediaaudio.CheckMacMicAuth("Noduno Agent", false); err != nil {
		return err
	}
	return mediaaudio.CaptureMacMic(deviceID, sampleRate, latencyMs, stop, onPCM)
}
