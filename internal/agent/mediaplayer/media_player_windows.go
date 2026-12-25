//go:build windows

package mediaplayer

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/lock"
	"noduno/pkg/protocol"
)

type winMediaPlayer struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	pid     int
	ctlURL  string
	script  string
	locked  bool
	state   protocol.MediaPlayState
	stopped bool
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func freeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func RunHost(_ string) {}

func startPlatformMediaPlayer(req protocol.MediaPlayRequest) (mediaBackend, error) {
	port, err := freeLocalPort()
	if err != nil {
		return nil, err
	}
	title := req.Title
	if title == "" {
		title = filepath.Base(req.Source)
	}
	isAudio := req.Kind == "audio"
	fullscreen := req.Mode == "fullscreen" || req.Mode == "fullscreen_locked"
	locked := req.Mode == "fullscreen_locked" || req.Mode == "windowed_locked"

	if locked && !isAudio {
		lock.SetWindowsPolicies(true, lock.GetState().InternetDisabled)
	}

	psScript := mediaPlayerScript(req, title, port, isAudio, locked, fullscreen)

	tmpDir := `C:\ProgramData\Noduno`
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		tmpDir = os.TempDir()
	}
	tmpScript := filepath.Join(tmpDir, fmt.Sprintf("noduno-media-%d.ps1", port))
	if err := os.WriteFile(tmpScript, []byte(psScript), 0644); err != nil {
		if locked && !isAudio {
			st := lock.GetState()
			lock.SetWindowsPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
		}
		return nil, err
	}

	var (
		cmd *exec.Cmd
		pid int
	)

	if resp, herr := ipc.Call(ipc.Request{Op: "media.start", Command: tmpScript}, 8*time.Second); herr == nil && resp.OK {
		pid, _ = strconv.Atoi(strings.TrimSpace(resp.Output))
	} else {

		cmd = exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-File", tmpScript)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			_ = os.Remove(tmpScript)
			if locked && !isAudio {
				st := lock.GetState()
				lock.SetWindowsPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
			}
			return nil, err
		}
		pid = cmd.Process.Pid
	}

	p := &winMediaPlayer{
		cmd:    cmd,
		pid:    pid,
		ctlURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		script: tmpScript,
		locked: locked && !isAudio,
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
	if cmd != nil {
		go func() {
			_ = cmd.Wait()
			p.cleanup()
		}()
	}
	return p, nil
}

func (p *winMediaPlayer) cleanup() {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	p.state.Active = false
	p.state.Playing = false
	script := p.script
	wasLocked := p.locked
	p.mu.Unlock()
	if script != "" {
		_ = os.Remove(script)
	}
	if wasLocked {
		st := lock.GetState()
		lock.SetWindowsPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
	}
}

func (p *winMediaPlayer) call(path string) error {
	cli := &http.Client{Timeout: 2 * time.Second}
	resp, err := cli.Get(p.ctlURL + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var live struct {
		Active      bool    `json:"active"`
		Playing     bool    `json:"playing"`
		Ended       bool    `json:"ended"`
		Volume      int     `json:"volume"`
		Muted       bool    `json:"muted"`
		PositionSec float64 `json:"position_sec"`
		DurationSec float64 `json:"duration_sec"`
		Error       string  `json:"error"`
	}
	if json.NewDecoder(resp.Body).Decode(&live) == nil {
		p.mu.Lock()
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
	return nil
}

func (p *winMediaPlayer) Pause() error  { return p.call("/pause") }
func (p *winMediaPlayer) Resume() error { return p.call("/resume") }
func (p *winMediaPlayer) Seek(absSec, deltaSec float64) error {
	if deltaSec != 0 {
		return p.call("/seek?delta=" + strconv.FormatFloat(deltaSec, 'f', 2, 64))
	}
	return p.call("/seek?abs=" + strconv.FormatFloat(absSec, 'f', 2, 64))
}
func (p *winMediaPlayer) SetVolume(vol int) error {
	return p.call("/volume?v=" + strconv.Itoa(vol))
}
func (p *winMediaPlayer) SetMuted(muted bool) error {
	m := "0"
	if muted {
		m = "1"
	}
	return p.call("/mute?m=" + m)
}
func (p *winMediaPlayer) Stop() error {
	_ = p.call("/stop")
	p.mu.Lock()
	cmd := p.cmd
	pid := p.pid
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	} else if pid > 0 {
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Kill()
		}
	}
	p.cleanup()
	return nil
}
func (p *winMediaPlayer) Status() protocol.MediaPlayState {
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	if !stopped {
		_ = p.call("/status")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}
