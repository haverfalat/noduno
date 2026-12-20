//go:build linux

package main

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

func captureAudioPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	args := []string{"--format=s16le", "--rate=" + strconv.Itoa(sampleRate), "--channels=1", "--latency-msec=" + strconv.Itoa(latencyMs)}
	if deviceID != "" {
		args = append(args, "--device="+deviceID)
	}
	cmd := exec.Command("parec", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("audio capture requires PulseAudio parec: %w", err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-stop:
			_ = cmd.Process.Kill()
		case <-done:
		}
	}()
	defer func() {
		_ = cmd.Process.Kill()
		close(done)
		_ = cmd.Wait()
	}()

	chunkSize := (sampleRate * 2 * latencyMs) / 1000
	if chunkSize < 640 {
		chunkSize = 640
	}
	buf := make([]byte, chunkSize)
	for {
		n, err := io.ReadFull(stdout, buf)
		if n > 0 {
			if !onPCM(buf[:n]) {
				return nil
			}
		}
		if err != nil {
			select {
			case <-stop:
				return nil
			default:
				return err
			}
		}
	}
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
			return captureAudioPCM(sink.MonitorSource, sampleRate, latencyMs, stop, onPCM)
		}
	}
	return fmt.Errorf("the selected playback output has no available monitor")
}
