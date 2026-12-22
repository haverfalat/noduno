//go:build darwin

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"noduno/internal/protocol"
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
	dir, err := os.MkdirTemp("", "noduno-mac-media-*")
	if err != nil {
		return nil, err
	}
	cmdFile := filepath.Join(dir, "cmd.json")
	stFile := filepath.Join(dir, "status.json")
	jsFile := filepath.Join(dir, "player.js")

	title := req.Title
	if title == "" {
		title = filepath.Base(req.Source)
	}
	isAudio := req.Kind == "audio"
	locked := req.Mode == "fullscreen_locked" || req.Mode == "windowed_locked"
	fullscreen := req.Mode == "fullscreen_locked"

	// Native macOS Cocoa + AVFoundation JXA host: plays local files & HTTP(S) URLs,
	// supports video-as-background-audio, true borderless locked fullscreen (NSScreenSaverWindowLevel),
	// keep-open-at-end, loop, and live pause/resume/seek/volume/mute/stop via cmd.json/status.json.
	jxa := fmt.Sprintf(`
ObjC.import('Cocoa');
ObjC.import('AVFoundation');
ObjC.import('CoreMedia');

var src = %q;
var isAudio = %v;
var locked = %v;
var fullscreen = %v;
var keepOpen = %v;
var loopPlay = %v;
var initVol = %.2f;
var initMuted = %v;
var winTitle = %q;
var cmdPath = %q;
var stPath = %q;

var app = $.NSApplication.sharedApplication;
app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);

var nsUrl = (src.indexOf('http://') === 0 || src.indexOf('https://') === 0)
  ? $.NSURL.URLWithString(src)
  : $.NSURL.fileURLWithPath(src);
var player = $.AVPlayer.playerWithURL(nsUrl);
player.volume = initVol;
player.muted = initMuted;

var win = null;
if (!isAudio) {
  var screenFrame = $.NSScreen.mainScreen.frame;
  var style = fullscreen
    ? $.NSWindowStyleMaskBorderless
    : (locked ? $.NSWindowStyleMaskTitled : ($.NSWindowStyleMaskTitled | $.NSWindowStyleMaskClosable | $.NSWindowStyleMaskResizable));
  var rect = fullscreen ? screenFrame : $.NSMakeRect(160, 140, 960, 540);
  win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(rect, style, $.NSBackingStoreBuffered, false);
  win.title = winTitle;
  win.backgroundColor = $.NSColor.blackColor;
  if (fullscreen) {
    win.level = $.NSScreenSaverWindowLevel;
    win.collectionBehavior = $.NSWindowCollectionBehaviorCanJoinAllSpaces | $.NSWindowCollectionBehaviorFullScreenAuxiliary;
  } else if (locked) {
    win.level = $.NSFloatingWindowLevel;
  }
  win.contentView.wantsLayer = true;
  var layer = $.AVPlayerLayer.playerLayerWithPlayer(player);
  layer.frame = win.contentView.bounds;
  layer.autoresizingMask = $.kCALayerWidthSizable | $.kCALayerHeightSizable;
  layer.videoGravity = $.AVLayerVideoGravityResizeAspect;
  win.contentView.layer.addSublayer(layer);
  win.makeKeyAndOrderFront(null);
  app.activateIgnoringOtherApps(true);
}

var isPlaying = true;
var isEnded = false;
var lastSeq = 0;

function writeStatus() {
  var pos = 0;
  var dur = 0;
  try {
    var ct = player.currentTime;
    if (ct.timescale > 0) pos = ct.value / ct.timescale;
    var item = player.currentItem;
    if (item) {
      var dt = item.duration;
      if (dt.timescale > 0 && isFinite(dt.value / dt.timescale)) dur = dt.value / dt.timescale;
    }
  } catch (e) {}
  if (dur > 0 && pos >= dur - 0.15 && isPlaying) {
    if (loopPlay) {
      player.seekToTime($.CMTimeMakeWithSeconds(0, 600));
      player.play;
    } else if (keepOpen) {
      player.pause;
      isPlaying = false;
      isEnded = true;
    } else {
      app.terminate(null);
      return;
    }
  }
  var obj = {
    active: true,
    playing: isPlaying,
    ended: isEnded,
    volume: Math.round(player.volume * 100),
    muted: !!player.muted,
    position_sec: Math.round(pos * 100) / 100,
    duration_sec: Math.round(dur * 100) / 100
  };
  var str = $.NSString.stringWithUTF8String(JSON.stringify(obj));
  str.writeToFileAtomicallyEncodingError(stPath, true, $.NSUTF8StringEncoding, null);
}

ObjC.registerSubclass({
  name: 'NodunoMediaTick',
  superclass: 'NSObject',
  methods: {
    'tick:': {
      types: ['void', ['id']],
      implementation: function(timer) {
        try {
          var raw = $.NSString.stringWithContentsOfFileEncodingError(cmdPath, $.NSUTF8StringEncoding, null);
          if (raw && !raw.isNil()) {
            var c = JSON.parse(ObjC.unwrap(raw));
            if (c && c.seq && c.seq > lastSeq) {
              lastSeq = c.seq;
              if (c.op === 'pause') { player.pause; isPlaying = false; }
              else if (c.op === 'resume') { isEnded = false; player.play; isPlaying = true; }
              else if (c.op === 'volume') { player.volume = Math.max(0, Math.min(1, c.volume / 100.0)); }
              else if (c.op === 'mute') { player.muted = !!c.muted; }
              else if (c.op === 'seek') {
                var target = c.abs || 0;
                if (c.delta) {
                  var ct = player.currentTime;
                  var cur = ct.timescale > 0 ? (ct.value / ct.timescale) : 0;
                  target = Math.max(0, cur + c.delta);
                }
                player.seekToTime($.CMTimeMakeWithSeconds(target, 600));
              }
              else if (c.op === 'stop') { player.pause; app.terminate(null); return; }
            }
          }
        } catch (e) {}
        writeStatus();
      }
    }
  }
});

var ticker = $.NodunoMediaTick.alloc.init;
$.NSTimer.scheduledTimerWithTimeIntervalTargetSelectorUserInfoRepeats(0.1, ticker, 'tick:', null, true);
player.play;
writeStatus();
app.run;
`, req.Source, isAudio, locked, fullscreen, req.KeepOpenAtEnd, req.Loop, float64(req.Volume)/100.0, req.Muted, title, cmdFile, stFile)

	if err := os.WriteFile(jsFile, []byte(jxa), 0600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	cmd := exec.Command("osascript", "-l", "JavaScript", jsFile)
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
	return os.Rename(tmp, p.cmdFile)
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
				Active      bool    `json:"active"`
				Playing     bool    `json:"playing"`
				Ended       bool    `json:"ended"`
				Volume      int     `json:"volume"`
				Muted       bool    `json:"muted"`
				PositionSec float64 `json:"position_sec"`
				DurationSec float64 `json:"duration_sec"`
			}
			if json.Unmarshal(raw, &live) == nil {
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
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

var _ = strings.TrimSpace
