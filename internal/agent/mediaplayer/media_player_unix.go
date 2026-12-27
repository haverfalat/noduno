//go:build linux

package mediaplayer

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"noduno/pkg/protocol"
)

type unixMediaPlayer struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	state   protocol.MediaPlayState
	started time.Time
	paused  bool
	stopped bool
}

func RunHost(_ string) {}

func startPlatformMediaPlayer(req protocol.MediaPlayRequest) (mediaBackend, error) {
	title := req.Title
	if title == "" {
		title = filepath.Base(req.Source)
	}
	var cmd *exec.Cmd
	if mpv, err := exec.LookPath("mpv"); err == nil {
		return startMPV(mpv, req)
	} else if req.Prepare {
		return nil, fmt.Errorf("install mpv for synchronized media playback")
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
		return nil, fmt.Errorf("media playback requires mpv or ffplay")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &unixMediaPlayer{
		cmd:     cmd,
		started: time.Now(),
		state: protocol.MediaPlayState{
			Active: true,
			Kind:   req.Kind,
			Source: req.Source,
			Title:  title,
			Mode:   req.Mode,
			Ready:  true, Playing: true,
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
