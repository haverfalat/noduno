//go:build linux

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"noduno/internal/protocol"
)

type unixMediaPlayer struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	state   protocol.MediaPlayState
	started time.Time
	paused  bool
	stopped bool
}

func runMediaHost(_ string) {}

func startPlatformMediaPlayer(req protocol.MediaPlayRequest) (mediaBackend, error) {
	title := req.Title
	if title == "" {
		title = filepath.Base(req.Source)
	}
	var cmd *exec.Cmd
	if mpv, err := exec.LookPath("mpv"); err == nil {
		args := []string{"--volume=" + strconv.Itoa(req.Volume)}
		if req.Muted {
			args = append(args, "--mute=yes")
		}
		if req.Kind == "audio" {
			args = append(args, "--no-video")
		} else {
			if req.Mode == "fullscreen_locked" {
				args = append(args, "--fs", "--ontop", "--no-border")
			} else if req.Mode == "windowed_locked" {
				args = append(args, "--ontop")
			}
		}
		if req.KeepOpenAtEnd {
			args = append(args, "--keep-open=yes")
		}
		if req.Loop {
			args = append(args, "--loop-file=inf")
		}
		args = append(args, req.Source)
		cmd = exec.Command(mpv, args...)
	} else if req.Kind == "audio" && runtime.GOOS == "darwin" {
		cmd = exec.Command("afplay", "-v", strconv.FormatFloat(float64(req.Volume)/100.0, 'f', 2, 64), req.Source)
	} else if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", req.Source)
	} else if ffplay, err := exec.LookPath("ffplay"); err == nil {
		args := []string{"-autoexit", "-volume", strconv.Itoa(req.Volume)}
		if req.Kind == "audio" {
			args = append(args, "-nodisp")
		} else if req.Mode == "fullscreen_locked" {
			args = append(args, "-fs")
		}
		args = append(args, req.Source)
		cmd = exec.Command(ffplay, args...)
	} else {
		return nil, fmt.Errorf("media playback requires mpv or ffplay (macOS supports afplay/open natively)")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &unixMediaPlayer{
		cmd:     cmd,
		started: time.Now(),
		state: protocol.MediaPlayState{
			Active:        true,
			Kind:          req.Kind,
			Source:        req.Source,
			Title:         title,
			Mode:          req.Mode,
			Playing:       true,
			KeepOpenAtEnd: req.KeepOpenAtEnd,
			Loop:          req.Loop,
			Volume:        req.Volume,
			Muted:         req.Muted,
			Controller:    req.Controller,
		},
	}
	go func() {
		_ = cmd.Wait()
		p.mu.Lock()
		p.stopped = true
		p.state.Active = false
		p.state.Playing = false
		p.state.Ended = true
		p.mu.Unlock()
	}()
	return p, nil
}

func (p *unixMediaPlayer) Pause() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil && p.cmd.Process != nil && !p.paused {
		_ = p.cmd.Process.Signal(syscall.SIGSTOP)
		p.paused = true
		p.state.Playing = false
	}
	return nil
}

func (p *unixMediaPlayer) Resume() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil && p.cmd.Process != nil && p.paused {
		_ = p.cmd.Process.Signal(syscall.SIGCONT)
		p.paused = false
		p.state.Playing = true
	}
	return nil
}

func (p *unixMediaPlayer) Seek(_, _ float64) error { return nil }
func (p *unixMediaPlayer) SetVolume(vol int) error {
	p.mu.Lock()
	p.state.Volume = vol
	p.mu.Unlock()
	return nil
}
func (p *unixMediaPlayer) SetMuted(muted bool) error {
	p.mu.Lock()
	p.state.Muted = muted
	p.mu.Unlock()
	return nil
}
func (p *unixMediaPlayer) Stop() error {
	p.mu.Lock()
	cmd := p.cmd
	p.stopped = true
	p.state.Active = false
	p.state.Playing = false
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGCONT)
		_ = cmd.Process.Kill()
	}
	return nil
}
func (p *unixMediaPlayer) Status() protocol.MediaPlayState {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state
	if st.Active && st.Playing {
		st.PositionSec = time.Since(p.started).Seconds()
	}
	return st
}
