//go:build linux

package main

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
)

type linuxPlayProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

func spawnLinuxPlay(deviceID string, sampleRate int) (*linuxPlayProc, error) {
	args := []string{"--format=s16le", "--rate=" + strconv.Itoa(sampleRate), "--channels=1", "--latency-msec=80", "--process-time-msec=20"}
	if deviceID != "" && deviceID != "default" && deviceID != "all" {
		args = append(args, "--device="+deviceID)
	}
	cmd := exec.Command("pacat", args...)
	in, err := cmd.StdinPipe()
	if err == nil {
		if startErr := cmd.Start(); startErr == nil {
			return &linuxPlayProc{cmd: cmd, stdin: in}, nil
		}
	}
	// Fallback to ALSA aplay if PulseAudio/PipeWire pacat is unavailable.
	cmd = exec.Command("aplay", "-q", "-t", "raw", "-f", "S16_LE", "-r", strconv.Itoa(sampleRate), "-c", "1")
	in, err = cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("audio playback requires pacat or aplay: %w", err)
	}
	return &linuxPlayProc{cmd: cmd, stdin: in}, nil
}

type agentAudioPlayer struct {
	mu    sync.Mutex
	procs []*linuxPlayProc
}

func newAgentAudioPlayer(deviceID string, sampleRate int) (*agentAudioPlayer, error) {
	var procs []*linuxPlayProc
	if deviceID == "all" {
		if sinks, err := playbackSinks(); err == nil {
			for _, s := range sinks {
				if p, err := spawnLinuxPlay(s.Name, sampleRate); err == nil {
					procs = append(procs, p)
				}
			}
		}
	}
	if len(procs) == 0 {
		p, err := spawnLinuxPlay(deviceID, sampleRate)
		if err != nil {
			return nil, err
		}
		procs = append(procs, p)
	}
	return &agentAudioPlayer{procs: procs}, nil
}

func (p *agentAudioPlayer) Write(pcm []byte) {
	if p == nil || len(pcm) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, proc := range p.procs {
		if proc != nil && proc.stdin != nil {
			_, _ = proc.stdin.Write(pcm)
		}
	}
}

func (p *agentAudioPlayer) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, proc := range p.procs {
		if proc == nil {
			continue
		}
		if proc.stdin != nil {
			_ = proc.stdin.Close()
		}
		if proc.cmd != nil && proc.cmd.Process != nil {
			_ = proc.cmd.Process.Kill()
			_ = proc.cmd.Wait()
		}
	}
	p.procs = nil
}
