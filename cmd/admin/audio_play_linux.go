//go:build linux

package main

import (
	"io"
	"os/exec"
	"strconv"
)

type audioPlayer struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

func newAudioPlayer(sampleRate int) *audioPlayer {
	cmd := exec.Command("pacat", "--format=s16le", "--rate="+strconv.Itoa(sampleRate), "--channels=1", "--latency-msec=80", "--process-time-msec=20")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	if err := cmd.Start(); err != nil {
		return nil
	}
	return &audioPlayer{cmd: cmd, stdin: in}
}

func (p *audioPlayer) Write(pcm []byte) {
	if p != nil && p.stdin != nil && len(pcm) > 0 {
		_, _ = p.stdin.Write(pcm)
	}
}

func (p *audioPlayer) Close() {
	if p == nil {
		return
	}
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
}
