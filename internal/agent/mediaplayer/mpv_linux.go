package mediaplayer

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"noduno/pkg/protocol"
)

type mpvPlayer struct {
	cmd     *exec.Cmd
	path    string
	state   protocol.MediaPlayState
	exited  atomic.Bool
	waiting bool
	pending string
}

func startMPV(exe string, req protocol.MediaPlayRequest) (mediaBackend, error) {
	dir, err := os.MkdirTemp("", "noduno-player-")
	if err != nil {
		return nil, err
	}
	p := &mpvPlayer{path: filepath.Join(dir, "player.sock"), waiting: req.Prepare,
		state: protocol.MediaPlayState{Active: true, Kind: req.Kind, Mode: req.Mode, Title: req.Title, Controller: req.Controller, Loop: req.Loop, KeepOpenAtEnd: req.KeepOpenAtEnd, Volume: req.Volume, Muted: req.Muted}}
	args := []string{"--no-config", "--input-ipc-server=" + p.path, "--volume=" + strconv.Itoa(req.Volume), "--no-terminal"}
	if req.Muted {
		args = append(args, "--mute=yes")
	}
	if req.Loop {
		args = append(args, "--loop-file=inf")
	}
	if req.KeepOpenAtEnd {
		args = append(args, "--keep-open=yes")
	}
	if req.Prepare {
		args = append(args, "--pause=yes")
	}
	if req.Kind == "audio" {
		args = append(args, "--no-video")
	} else if req.Mode == "fullscreen_locked" || req.Mode == "fullscreen" {
		args = append(args, "--fs", "--ontop", "--no-border", "--force-window=immediate", "--no-osc", "--input-default-bindings=no", "--osd-level=0")
		if req.Prepare {
			args = append(args, "--vf=@waiting:lavfi=[drawbox=color=black:t=fill]")
		}
	} else if req.Prepare {
		args = append(args, "--window-minimized=yes")
	}
	if req.MediaUpload {
		p.pending = req.Source
		args = append(args, "--idle=yes")
	} else {
		args = append(args, "--", req.Source)
	}
	p.cmd = exec.Command(exe, args...)
	if err = p.cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	go func() { _ = p.cmd.Wait(); p.exited.Store(true); _ = os.RemoveAll(dir) }()
	return p, nil
}

func (p *mpvPlayer) exchange(commands ...[]any) ([]any, error) {
	c, err := net.DialTimeout("unix", p.path, time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	enc, dec := json.NewEncoder(c), json.NewDecoder(c)
	for i, cmd := range commands {
		if err := enc.Encode(map[string]any{"command": cmd, "request_id": i + 1}); err != nil {
			return nil, err
		}
	}
	results := make([]any, len(commands))
	for count := 0; count < len(commands); {
		var reply struct {
			ID    int `json:"request_id"`
			Data  any
			Error string
		}
		if err := dec.Decode(&reply); err != nil {
			return nil, err
		}
		if reply.ID < 1 || reply.ID > len(commands) {
			continue
		}
		if reply.Error != "success" && commands[reply.ID-1][0] != "get_property" {
			return nil, fmt.Errorf("mpv: %s", reply.Error)
		}
		results[reply.ID-1] = reply.Data
		count++
	}
	return results, nil
}
func (p *mpvPlayer) set(key string, v any) error {
	_, err := p.exchange([]any{"set_property", key, v})
	return err
}
func (p *mpvPlayer) Pause() error { return p.set("pause", true) }
func (p *mpvPlayer) Resume() error {
	if p.waiting && p.state.Kind != "audio" {
		if p.state.Mode == "fullscreen_locked" || p.state.Mode == "fullscreen" {
			if _, err := p.exchange([]any{"vf", "remove", "@waiting"}); err != nil {
				return err
			}
		} else {
			_ = p.set("window-minimized", false)
		}
	}
	p.waiting = false
	if p.state.Ended {
		if err := p.Seek(0, 0); err != nil {
			return err
		}
	}
	return p.set("pause", false)
}
func (p *mpvPlayer) Seek(abs, delta float64) error {
	mode := "absolute+exact"
	if delta != 0 {
		abs, mode = delta, "relative+exact"
	}
	_, err := p.exchange([]any{"seek", abs, mode})
	return err
}
func (p *mpvPlayer) SetVolume(v int) error { return p.set("volume", v) }
func (p *mpvPlayer) SetMuted(v bool) error { return p.set("mute", v) }
func (p *mpvPlayer) Stop() error {
	if !p.exited.Load() {
		_ = p.cmd.Process.Kill()
	}
	return nil
}
func (p *mpvPlayer) Status() protocol.MediaPlayState {
	if p.exited.Load() {
		p.state.Active = false
		p.state.Playing = false
		return p.state
	}
	if p.pending != "" {
		if _, err := os.Stat(p.pending); err != nil {
			return p.state
		}
		if _, err := p.exchange([]any{"loadfile", p.pending, "replace"}); err != nil {
			return p.state
		}
		p.pending = ""
		_ = p.set("idle", false)
	}
	var cmds [][]any
	for _, key := range []string{"time-pos", "duration", "pause", "volume", "mute", "eof-reached", "core-idle", "track-list"} {
		cmds = append(cmds, []any{"get_property", key})
	}
	values, err := p.exchange(cmds...)
	if err != nil {
		return p.state
	}
	pos, ok := values[0].(float64)
	tracks, _ := values[7].([]any)
	p.state.Ready = ok && len(tracks) > 0
	p.state.PositionSec = pos
	p.state.DurationSec, _ = values[1].(float64)
	p.state.Ended = values[5] == true
	p.state.Playing = p.state.Ready && !p.state.Ended && values[2] == false && values[6] != true
	if v, ok := values[3].(float64); ok {
		p.state.Volume = int(v + 0.5)
	}
	p.state.Muted = values[4] == true
	return p.state
}
