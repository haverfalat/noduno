//go:build linux

package audio

import (
	"fmt"
	"strings"

	mediaaudio "noduno/pkg/media/audio"
)

func captureAudioPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	return mediaaudio.CaptureLinuxPCM(deviceID, sampleRate, latencyMs, stop, onPCM)
}

func captureOutputPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if deviceID == "" || deviceID == "all" {
		id, err := pactl("get-default-sink")
		if err != nil {
			return fmt.Errorf("find default playback output: %w", err)
		}
		deviceID = strings.TrimSpace(string(id))
	}
	sinks, err := playbackSinks()
	if err != nil {
		return fmt.Errorf("list playback outputs: %w", err)
	}
	for _, sink := range sinks {
		if sink.Name == deviceID && sink.MonitorSource != "" {
			return mediaaudio.CaptureLinuxPCM(sink.MonitorSource, sampleRate, latencyMs, stop, onPCM)
		}
	}
	return fmt.Errorf("the selected playback output has no available monitor")
}
