//go:build darwin && cgo

package mediaplayer

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"noduno/pkg/protocol"
)

type macMediaPlayer struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	dir     string
	cmdFile string
	stFile  string
	seq     atomic.Int64
	state   protocol.MediaPlayState
	stopped bool
}

func startPlatformMediaPlayer(req protocol.MediaPlayRequest) (mediaBackend, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "noduno-mac-media-*")
	if err != nil {
		return nil, err
	}
	cmdFile := filepath.Join(dir, "cmd.json")
	stFile := filepath.Join(dir, "status.json")
	cfgFile := filepath.Join(dir, "cfg.json")

	title := req.Title
	if title == "" {
		title = filepath.Base(req.Source)
	}
	cfg := macMediaHostConfig{
		Prepare:       req.Prepare,
		Upload:        req.MediaUpload,
		Source:        req.Source,
		Title:         title,
		CmdPath:       cmdFile,
		StatusPath:    stFile,
		IsAudio:       req.Kind == "audio",
		Locked:        req.Mode == "fullscreen_locked" || req.Mode == "windowed_locked",
		Fullscreen:    req.Mode == "fullscreen" || req.Mode == "fullscreen_locked",
		KeepOpenAtEnd: req.KeepOpenAtEnd,
		Loop:          req.Loop,
		Volume:        req.Volume,
		Muted:         req.Muted,
	}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgFile, raw, 0600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	cmd := exec.Command(exe, "-media-host", cfgFile)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	p := &macMediaPlayer{
		cmd:     cmd,
		dir:     dir,
		cmdFile: cmdFile,
		stFile:  stFile,
		state: protocol.MediaPlayState{
			Active:        true,
			Kind:          req.Kind,
			Source:        req.Source,
			Title:         title,
			Mode:          req.Mode,
			Playing:       !req.Prepare,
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
		p.mu.Unlock()
		_ = os.RemoveAll(dir)
	}()
	return p, nil
}

func (p *macMediaPlayer) sendCmd(payload map[string]any) error {
	payload["seq"] = p.seq.Add(1)
	raw, _ := json.Marshal(payload)
	tmp := p.cmdFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.cmdFile); err != nil {
		return err
	}
	if payload["op"] == "stop" {
		return nil
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		time.Sleep(25 * time.Millisecond)
		var status struct{ Seq int64 }
		raw, err := os.ReadFile(p.stFile)
		if err == nil && json.Unmarshal(raw, &status) == nil && status.Seq >= p.seq.Load() {
			return nil
		}
	}
	return fmt.Errorf("macOS player did not acknowledge command")
}

func (p *macMediaPlayer) Pause() error {
	p.mu.Lock()
	p.state.Playing = false
	p.mu.Unlock()
	return p.sendCmd(map[string]any{"op": "pause"})
}
func (p *macMediaPlayer) Resume() error {
	p.mu.Lock()
	p.state.Playing = true
	p.state.Ended = false
	p.mu.Unlock()
	return p.sendCmd(map[string]any{"op": "resume"})
}
func (p *macMediaPlayer) Seek(absSec, deltaSec float64) error {
	return p.sendCmd(map[string]any{"op": "seek", "abs": absSec, "delta": deltaSec})
}
func (p *macMediaPlayer) SetVolume(vol int) error {
	p.mu.Lock()
	p.state.Volume = vol
	p.mu.Unlock()
	return p.sendCmd(map[string]any{"op": "volume", "volume": vol})
}
func (p *macMediaPlayer) SetMuted(muted bool) error {
	p.mu.Lock()
	p.state.Muted = muted
	p.mu.Unlock()
	return p.sendCmd(map[string]any{"op": "mute", "muted": muted})
}
func (p *macMediaPlayer) Stop() error {
	_ = p.sendCmd(map[string]any{"op": "stop"})
	p.mu.Lock()
	cmd := p.cmd
	p.stopped = true
	p.state.Active = false
	p.state.Playing = false
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = os.RemoveAll(p.dir)
	return nil
}
func (p *macMediaPlayer) Status() protocol.MediaPlayState {
	p.mu.Lock()
	stopped := p.stopped
	stFile := p.stFile
	p.mu.Unlock()
	if !stopped {
		if raw, err := os.ReadFile(stFile); err == nil {
			var live struct {
				Ready       bool
				Active      bool    `json:"active"`
				Playing     bool    `json:"playing"`
				Ended       bool    `json:"ended"`
				Volume      int     `json:"volume"`
				Muted       bool    `json:"muted"`
				PositionSec float64 `json:"position_sec"`
				DurationSec float64 `json:"duration_sec"`
				Error       string  `json:"error"`
			}
			if json.Unmarshal(raw, &live) == nil {
				p.mu.Lock()
				p.state.Ready = live.Ready
				p.state.Active = live.Active
				p.state.Playing = live.Playing
				p.state.Ended = live.Ended
				p.state.Volume = live.Volume
				p.state.Muted = live.Muted
				p.state.PositionSec = live.PositionSec
				p.state.DurationSec = live.DurationSec
				p.state.Error = live.Error
				p.mu.Unlock()
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}
