//go:build windows

package main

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
	"time"

	"noduno/internal/protocol"
)

type winMediaPlayer struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	ctlURL  string
	script  string
	state   protocol.MediaPlayState
	stopped bool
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

func runMediaHost(_ string) {}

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
	locked := req.Mode == "fullscreen_locked" || req.Mode == "windowed_locked"
	fullscreen := req.Mode == "fullscreen_locked"

	psScript := fmt.Sprintf(`
Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase
$src = %q
$isAudio = $%v
$locked = $%v
$fullscreen = $%v
$keepOpen = $%v
$loop = $%v
$initVol = %.2f
$initMuted = $%v

$win = New-Object System.Windows.Window
$win.Title = %q
$win.Background = [System.Windows.Media.Brushes]::Black
$win.ShowInTaskbar = -not $locked
if ($isAudio) {
  $win.Width = 1; $win.Height = 1; $win.Opacity = 0; $win.WindowStyle = 'None'; $win.ShowInTaskbar = $false
} elseif ($fullscreen) {
  $win.WindowStyle = 'None'
  $win.WindowState = 'Maximized'
  $win.Topmost = $true
} elseif ($locked) {
  $win.Width = 960; $win.Height = 540
  $win.WindowStyle = 'SingleBorderWindow'
  $win.Topmost = $true
} else {
  $win.Width = 960; $win.Height = 540
}

$me = New-Object System.Windows.Controls.MediaElement
$me.LoadedBehavior = 'Manual'
$me.UnloadedBehavior = 'Manual'
$me.Stretch = 'Uniform'
$me.Volume = $initVol
$me.IsMuted = $initMuted
$me.Source = [Uri]$src
$win.Content = $me

$script:allowClose = $false
$script:playing = $true
$script:ended = $false

$win.Add_Closing({
  param($s, $e)
  if ($locked -and -not $script:allowClose) { $e.Cancel = $true }
})
$win.Add_PreviewKeyDown({
  param($s, $e)
  if ($locked -and ($e.Key -eq [System.Windows.Input.Key]::Escape -or ($e.SystemKey -eq [System.Windows.Input.Key]::F4))) {
    $e.Handled = $true
  }
})
$me.Add_MediaEnded({
  if ($loop) {
    $me.Position = [TimeSpan]::Zero
    $me.Play()
  } elseif ($keepOpen) {
    $script:playing = $false
    $script:ended = $true
    $me.Pause()
  } else {
    $script:allowClose = $true
    $win.Close()
  }
})

$listener = New-Object System.Net.HttpListener
$listener.Prefixes.Add("http://127.0.0.1:%d/")
$listener.Start()
$script:pendingAr = $listener.BeginGetContext($null, $null)

$timer = New-Object System.Windows.Threading.DispatcherTimer
$timer.Interval = [TimeSpan]::FromMilliseconds(40)
$timer.Add_Tick({
  while ($listener.IsListening -and $script:pendingAr -ne $null -and $script:pendingAr.IsCompleted) {
    $ctx = $null
    try {
      $ctx = $listener.EndGetContext($script:pendingAr)
    } catch {
      $script:pendingAr = $null
      break
    }
    try {
      $script:pendingAr = $listener.BeginGetContext($null, $null)
    } catch {
      $script:pendingAr = $null
    }
    try {
      $path = $ctx.Request.Url.AbsolutePath
      $q = $ctx.Request.QueryString
      switch ($path) {
        "/pause"  { $me.Pause(); $script:playing = $false }
        "/resume" { $script:ended = $false; $me.Play(); $script:playing = $true }
        "/seek"   {
          $abs = $q["abs"]; $delta = $q["delta"]
          if ($abs) { $me.Position = [TimeSpan]::FromSeconds([double]$abs) }
          elseif ($delta) {
            $np = $me.Position.TotalSeconds + [double]$delta
            if ($np -lt 0) { $np = 0 }
            $me.Position = [TimeSpan]::FromSeconds($np)
          }
        }
        "/volume" { $me.Volume = [math]::Max(0.0, [math]::Min(1.0, ([double]$q["v"]) / 100.0)) }
        "/mute"   { $me.IsMuted = ($q["m"] -eq "1") }
        "/stop"   { $script:allowClose = $true; $me.Stop(); $win.Close() }
      }
      $dur = 0.0
      if ($me.NaturalDuration.HasTimeSpan) { $dur = $me.NaturalDuration.TimeSpan.TotalSeconds }
      $pos = $me.Position.TotalSeconds
      $json = "{""active"":true,""playing"":$($script:playing.ToString().ToLower()),""ended"":$($script:ended.ToString().ToLower()),""volume"":$([int]($me.Volume*100)),""muted"":$($me.IsMuted.ToString().ToLower()),""position_sec"":$([math]::Round($pos,2)),""duration_sec"":$([math]::Round($dur,2))}"
      $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
      $ctx.Response.ContentType = "application/json"
      $ctx.Response.OutputStream.Write($bytes, 0, $bytes.Length)
      $ctx.Response.Close()
    } catch {}
  }
})
$timer.Start()
$win.Add_Loaded({ $me.Play() })
$win.ShowDialog() | Out-Null
try { $listener.Stop() } catch {}
`, req.Source, isAudio, locked, fullscreen, req.KeepOpenAtEnd, req.Loop, float64(req.Volume)/100.0, req.Muted, title, port)

	tmpScript := filepath.Join(os.TempDir(), fmt.Sprintf("noduno-media-%d.ps1", port))
	if err := os.WriteFile(tmpScript, []byte(psScript), 0600); err != nil {
		return nil, err
	}

	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-ExecutionPolicy", "Bypass", "-File", tmpScript)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(tmpScript)
		return nil, err
	}

	p := &winMediaPlayer{
		cmd:    cmd,
		ctlURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		script: tmpScript,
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
		_ = os.Remove(tmpScript)
		p.mu.Lock()
		p.stopped = true
		p.state.Active = false
		p.state.Playing = false
		p.mu.Unlock()
	}()
	return p, nil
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
	script := p.script
	p.stopped = true
	p.state.Active = false
	p.state.Playing = false
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if script != "" {
		_ = os.Remove(script)
	}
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

var _ = strings.TrimSpace
