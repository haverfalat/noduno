//go:build windows

package mediaplayer

import (
	"fmt"

	"noduno/pkg/protocol"
)

func mediaPlayerScript(req protocol.MediaPlayRequest, title string, port int, isAudio, locked, fullscreen bool) string {
	return fmt.Sprintf(`
Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase
$ErrorActionPreference = 'Stop'
$prepared = $%v
$awaitUpload = $%v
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
$me.ScrubbingEnabled = -not $isAudio
$win.Content = $me

$script:allowClose = $false
$script:playing = $false
$script:ready = $false
$script:ended = $false
$script:errMsg = ""

if ($prepared) {
  $me.Opacity = 0
  if (-not $fullscreen) { $win.Opacity = 0; $win.ShowInTaskbar = $false; $win.ShowActivated = $false; $win.IsEnabled = $false }
}
function Start-Playback {
  if (-not $isAudio) {
    $win.IsEnabled = $true
    $win.Opacity = 1
    if (-not $win.IsVisible) { $win.Show() }
    $win.ShowInTaskbar = -not $locked
    $me.Opacity = 1
  }
  if ($script:ended) { $me.Position = [TimeSpan]::Zero }
  $script:ended = $false
  $me.Play()
  $script:playing = $true
}
$me.Add_MediaOpened({
    if ($prepared) {
    $me.Pause()
    $me.Position = [TimeSpan]::Zero
  }
  $me.IsMuted = $initMuted
  $script:ready = $true
  if (-not $prepared) { Start-Playback }
})
$me.Add_MediaFailed({
  $script:errMsg = 'Windows could not decode or open this media'
  $script:playing = $false
  $script:allowClose = $true
  $win.Close()
})

function Open-Source {
  $me.IsMuted = $true
  if ($src -match '^https?://') {
    $me.Source = [Uri]$src
  } else {
    $me.Source = [Uri]([System.IO.Path]::GetFullPath($src))
  }
  $me.Play()
}

$win.Add_Closing({
  param($s, $e)
  if ($locked -and -not $script:allowClose) { $e.Cancel = $true }
})
$win.Add_Closed({
  try { $listener.Stop() } catch {}
  [System.Windows.Threading.Dispatcher]::ExitAllFrames()
})
if ($fullscreen -and $locked -and -not $isAudio) {
  $win.Add_PreviewKeyDown({ param($s,$e) $e.Handled = $true })
  $win.Add_PreviewMouseDown({ param($s,$e) $e.Handled = $true })
}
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

$listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, %d)
$listener.Start()
$timer = New-Object System.Windows.Threading.DispatcherTimer
$timer.Interval = [TimeSpan]::FromMilliseconds(35)
$deadline = [DateTime]::UtcNow.AddSeconds(95)
$timer.Add_Tick({
  if ($script:awaitUpload -and [IO.File]::Exists($src)) {
    $script:awaitUpload = $false
    Open-Source
  }
  if ($script:prepared -and [DateTime]::UtcNow -gt $deadline) {
    $script:allowClose = $true
    $win.Close()
    return
  }
  if ($listener.Pending()) {
    $client = $listener.AcceptTcpClient()
    try {
      $client.ReceiveTimeout = 500
      $stream = $client.GetStream()
      $reader = [IO.StreamReader]::new($stream)
      $line = $reader.ReadLine()
      $parts = $line.Split('?')
      $script:deadline = [DateTime]::UtcNow.AddSeconds(95)
      $path = $parts[0]
      $q = @{}
      if ($parts.Length -gt 1) {
        $pair = $parts[1].Split('=')
        $q[$pair[0]] = $pair[1]
      }
      switch ($path) {
        "/pause"  { $me.Pause(); $script:playing = $false }
        "/resume" { $script:prepared = $false; Start-Playback }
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
        "/stop"   { $script:allowClose = $true; $me.Stop() }
      }
      $dur = 0.0
      if ($me.NaturalDuration.HasTimeSpan) { $dur = $me.NaturalDuration.TimeSpan.TotalSeconds }
      $pos = $me.Position.TotalSeconds
      $json = @{
        active = -not $script:allowClose
        ready = $script:ready
        playing = $script:playing
        ended = $script:ended
        volume = [int]($me.Volume*100)
        muted = $me.IsMuted
        position_sec = [math]::Round($pos,2)
        duration_sec = [math]::Round($dur,2)
        error = $script:errMsg
      } | ConvertTo-Json -Compress
      $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
      $stream.Write($bytes, 0, $bytes.Length)
    } catch {} finally { $client.Close() }
    if ($script:allowClose) { $win.Close() }
  }
})
$timer.Start()
if ($prepared -and (-not $fullscreen -or $isAudio)) {
  $win.Show()
  $win.Hide()
} else {
  $win.Show()
}
if (-not $awaitUpload) { Open-Source }
[System.Windows.Threading.Dispatcher]::Run()
try { $listener.Stop() } catch {}
`, req.Prepare, req.MediaUpload, psQuote(req.Source), isAudio, locked, fullscreen, req.KeepOpenAtEnd, req.Loop, float64(req.Volume)/100.0, req.Muted, psQuote(title), port)
}
