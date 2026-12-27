//go:build windows

package mediaplayer

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

type winMediaPlayer struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	pid       int
	address   string
	started   time.Time
	lastReply time.Time
	script    string

	state   protocol.MediaPlayState
	stopped bool
}

func psQuote(s string) string {
	return "[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + base64.StdEncoding.EncodeToString([]byte(s)) + "'))"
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

	psScript := mediaPlayerScript(req, title, port, isAudio, locked, fullscreen)

	tmpDir := os.TempDir()
	if ipc.IsSession0() {
		tmpDir = filepath.Join(os.Getenv("ProgramData"), "Noduno")
	}
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		tmpDir = os.TempDir()
	}
	script, err := os.CreateTemp(tmpDir, "noduno-media-*.ps1")
	if err != nil {
		return nil, err
	}
	tmpScript := script.Name()
	_, err = script.WriteString("\ufeff" + psScript)
	closeErr := script.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmpScript)
		return nil, fmt.Errorf("could not write media player configuration")
	}

	var (
		cmd *exec.Cmd
		pid int
	)

	if ipc.IsSession0() {
		resp, herr := ipc.Call(ipc.Request{Op: "media.start", Command: tmpScript}, 8*time.Second)
		if herr != nil || !resp.OK {
			_ = os.Remove(tmpScript)
			return nil, fmt.Errorf("media playback requires an active desktop session")
		}
		pid, _ = strconv.Atoi(strings.TrimSpace(resp.Output))
	} else {
		cmd = exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-File", tmpScript)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			_ = os.Remove(tmpScript)
			return nil, err
		}
		pid = cmd.Process.Pid
	}

	p := &winMediaPlayer{
		cmd:     cmd,
		pid:     pid,
		address: fmt.Sprintf("127.0.0.1:%d", port),
		started: time.Now(),
		script:  tmpScript,

		state: protocol.MediaPlayState{
			Active:        true,
			Kind:          req.Kind,
			Source:        req.Source,
			Title:         title,
			Mode:          req.Mode,
			Playing:       false,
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
	p.mu.Unlock()
	if script != "" {
		_ = os.Remove(script)
	}
}

func (p *winMediaPlayer) call(path string) error {
	conn, err := net.DialTimeout("tcp", p.address, 400*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = fmt.Fprintln(conn, path); err != nil {
		return err
	}
	var live protocol.MediaPlayState
	if err = json.NewDecoder(io.LimitReader(conn, 16384)).Decode(&live); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil
	}
	if p.lastReply.IsZero() {
		_ = os.Remove(p.script)
	}
	p.lastReply = time.Now()
	live.Title, live.Kind, live.Mode = p.state.Title, p.state.Kind, p.state.Mode
	live.Loop, live.KeepOpenAtEnd, live.Controller = p.state.Loop, p.state.KeepOpenAtEnd, p.state.Controller
	p.state = live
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
	p.mu.Lock()
	done := p.stopped
	p.mu.Unlock()
	if done {
		return nil
	}
	err := p.call("/stop")
	p.mu.Lock()
	cmd := p.cmd
	pid := p.pid
	p.mu.Unlock()
	if err != nil && cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	} else if err != nil && pid > 0 && p.lastReply.IsZero() {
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
	if !stopped && p.call("/status") != nil {
		if (!p.lastReply.IsZero() && time.Since(p.lastReply) > 3*time.Second) || (p.lastReply.IsZero() && time.Since(p.started) > 15*time.Second) {
			p.cleanup()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}
