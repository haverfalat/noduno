//go:build windows

package mediaplayer

import (
	"fmt"

	"noduno/pkg/protocol"
)

func mediaPlayerScript(req protocol.MediaPlayRequest, title string, port int, isAudio, locked, fullscreen bool) string {
	return fmt.Sprintf(`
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
      $errEsc = ($script:errMsg -replace '\\','\\\\' -replace '"','\"' -replace "`+"`r"+`|`+"`n"+`',' ')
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
}
