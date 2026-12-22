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
	"syscall"
	"time"

	"noduno/internal/protocol"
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

// psQuote wraps s as a PowerShell literal single-quoted string so Windows paths
// with backslashes and URLs with '$' or '&' are never corrupted by Go %q escaping.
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
	fullscreen := req.Mode == "fullscreen" || req.Mode == "fullscreen_locked"
	locked := req.Mode == "fullscreen_locked" || req.Mode == "windowed_locked"

	// Apply Windows CAD / Task Manager / Power / Wi-Fi hardening while playing locked media.
	if locked && !isAudio {
		setWindowsLockPolicies(true, getDeviceLockState().InternetDisabled)
	}

	psScript := fmt.Sprintf(`
Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class NodunoWin32 {
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
}
"@ -ErrorAction SilentlyContinue

$src = %s
$isAudio = $%v
$locked = $%v
$fullscreen = $%v
$keepOpen = $%v
$loop = $%v
$initVol = %.2f
$initMuted = $%v

$win = New-Object System.Windows.Window
$win.Title = %s
$win.Background = [System.Windows.Media.Brushes]::Black
$win.WindowStartupLocation = 'CenterScreen'
$win.ShowInTaskbar = -not $locked
if ($isAudio) {
  $win.Width = 1; $win.Height = 1; $win.Opacity = 0; $win.WindowStyle = 'None'; $win.ShowInTaskbar = $false
} elseif ($fullscreen) {
  $win.WindowStyle = 'None'
  $win.ResizeMode = 'NoResize'
  $win.WindowState = 'Maximized'
  $win.Topmost = $true
} elseif ($locked) {
  $win.Width = 960; $win.Height = 540
  $win.WindowStyle = 'SingleBorderWindow'
  $win.Topmost = $true
} else {
  $win.Width = 960; $win.Height = 540
  $win.WindowStyle = 'SingleBorderWindow'
}

$me = New-Object System.Windows.Controls.MediaElement
$me.LoadedBehavior = 'Manual'
$me.UnloadedBehavior = 'Manual'
$me.Stretch = 'Uniform'
$me.Volume = $initVol
$me.IsMuted = $initMuted
$me.ScrubbingEnabled = $true
$win.Content = $me

$script:allowClose = $false
$script:playing = $true
$script:ended = $false
$script:errMsg = ""

$me.Add_MediaFailed({
  param($s, $e)
  if ($e.ErrorException) {
    $script:errMsg = $e.ErrorException.Message
  } else {
    $script:errMsg = "media playback failed"
  }
  $script:playing = $false
})

try {
  if ($src -match '^https?://') {
    $me.Source = [Uri]$src
  } else {
    $me.Source = [Uri]([System.IO.Path]::GetFullPath($src))
  }
} catch {
  $script:errMsg = $_.Exception.Message
  $script:playing = $false
}

$win.Add_Closing({
  param($s, $e)
  if ($locked -and -not $script:allowClose) { $e.Cancel = $true }
})
$win.Add_Closed({
  try { $listener.Stop() } catch {}
  [System.Windows.Threading.Dispatcher]::ExitAllFrames()
})
$win.Add_PreviewKeyDown({
  param($s, $e)
  if ($locked -and (
    $e.Key -eq [System.Windows.Input.Key]::Escape -or
    $e.Key -eq [System.Windows.Input.Key]::LWin -or
    $e.Key -eq [System.Windows.Input.Key]::RWin -or
    ($e.SystemKey -eq [System.Windows.Input.Key]::F4)
  )) {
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
  if (-not $isAudio -and $fullscreen -and -not $script:allowClose) {
    $hwnd = (New-Object System.Windows.Interop.WindowInteropHelper($win)).Handle
    if ($hwnd -ne [IntPtr]::Zero) { [NodunoWin32]::SetForegroundWindow($hwnd) | Out-Null }
  }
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
      $errEsc = ($script:errMsg -replace '\\','\\\\' -replace '"','\"' -replace "` + "`r" + `|` + "`n" + `',' ')
      $json = "{""active"":true,""playing"":$($script:playing.ToString().ToLower()),""ended"":$($script:ended.ToString().ToLower()),""volume"":$([int]($me.Volume*100)),""muted"":$($me.IsMuted.ToString().ToLower()),""position_sec"":$([math]::Round($pos,2)),""duration_sec"":$([math]::Round($dur,2)),""error"":""$errEsc""}"
      $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
      $ctx.Response.ContentType = "application/json"
      $ctx.Response.OutputStream.Write($bytes, 0, $bytes.Length)
      $ctx.Response.Close()
    } catch {}
  }
})
$timer.Start()

$win.Add_Loaded({
  if (-not $isAudio) {
    $hwnd = (New-Object System.Windows.Interop.WindowInteropHelper($win)).Handle
    if ($hwnd -ne [IntPtr]::Zero) {
      [NodunoWin32]::ShowWindow($hwnd, 5) | Out-Null
      [NodunoWin32]::SetForegroundWindow($hwnd) | Out-Null
    }
    $win.Activate() | Out-Null
    $win.Focus() | Out-Null
  }
  $me.Play()
})
$win.Show()
if (-not $isAudio) { $win.Activate() | Out-Null }
[System.Windows.Threading.Dispatcher]::Run()
try { $listener.Stop() } catch {}
`, psQuote(req.Source), isAudio, locked, fullscreen, req.KeepOpenAtEnd, req.Loop, float64(req.Volume)/100.0, req.Muted, psQuote(title), port)

	tmpDir := `C:\ProgramData\Noduno`
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		tmpDir = os.TempDir()
	}
	tmpScript := filepath.Join(tmpDir, fmt.Sprintf("noduno-media-%d.ps1", port))
	if err := os.WriteFile(tmpScript, []byte(psScript), 0644); err != nil {
		if locked && !isAudio {
			st := getDeviceLockState()
			setWindowsLockPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
		}
		return nil, err
	}

	var (
		cmd *exec.Cmd
		pid int
	)
	// Launch via the Session 1+ interactive helper so video windows are visible on
	// the logged-in user's desktop instead of trapped in Session 0.
	if resp, herr := sessionHelperCall(ipcRequest{Op: "media.start", Command: tmpScript}, 8*time.Second); herr == nil && resp.OK {
		pid, _ = strconv.Atoi(strings.TrimSpace(resp.Output))
	} else {
		// Fallback for interactive/non-service runs.
		cmd = exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-File", tmpScript)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			_ = os.Remove(tmpScript)
			if locked && !isAudio {
				st := getDeviceLockState()
				setWindowsLockPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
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
		st := getDeviceLockState()
		setWindowsLockPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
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
