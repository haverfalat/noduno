//go:build linux

package audio

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

func ListLinuxSources() []CaptureDevice {
	out, err := exec.Command("pactl", "list", "short", "sources").Output()
	if err != nil {
		return nil
	}
	defOut, _ := exec.Command("pactl", "get-default-source").Output()
	defName := strings.TrimSpace(string(defOut))
	var res []CaptureDevice
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		id := fields[1]
		kind := "input"
		name := id
		if strings.HasSuffix(id, ".monitor") {
			kind = "output"
			name = strings.TrimSuffix(id, ".monitor")
		}
		res = append(res, CaptureDevice{
			ID:      id,
			Name:    name,
			Kind:    kind,
			Default: id == defName,
		})
	}
	return res
}

func CaptureLinuxPCM(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	args := []string{"--format=s16le", "--rate=" + strconv.Itoa(sampleRate), "--channels=1", "--latency-msec=" + strconv.Itoa(latencyMs)}
	if deviceID != "" && deviceID != "default" {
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

	chunkSize := max(640, (sampleRate*2*latencyMs)/1000)
	buf := make([]byte, chunkSize)
	for {
		n, err := io.ReadFull(stdout, buf)
		if n > 0 && !onPCM(buf[:n]) {
			return nil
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
