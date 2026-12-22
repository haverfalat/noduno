//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework AVFoundation -framework CoreMedia -framework QuartzCore
#import <Cocoa/Cocoa.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include <stdlib.h>

@interface NodunoMediaWindow : NSWindow
@end
@implementation NodunoMediaWindow
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return YES; }
@end

@interface NodunoMediaHostDelegate : NSObject <NSWindowDelegate>
@property (nonatomic, retain) AVPlayer *player;
@property (nonatomic, retain) NSWindow *window;
@property (nonatomic, copy) NSString *cmdPath;
@property (nonatomic, copy) NSString *statusPath;
@property (nonatomic, assign) BOOL locked;
@property (nonatomic, assign) BOOL keepOpen;
@property (nonatomic, assign) BOOL loopPlay;
@property (nonatomic, assign) BOOL isPlaying;
@property (nonatomic, assign) BOOL isEnded;
@property (nonatomic, assign) BOOL allowClose;
@property (nonatomic, assign) long long lastSeq;
@end

@implementation NodunoMediaHostDelegate

- (BOOL)windowShouldClose:(NSWindow *)sender {
	if (self.locked && !self.allowClose) {
		return NO;
	}
	[self.player pause];
	[[NSApplication sharedApplication] terminate:nil];
	return YES;
}

- (void)writeStatus {
	@autoreleasepool {
		double pos = 0.0;
		double dur = 0.0;
		NSString *errMsg = @"";
		AVPlayerItem *item = self.player.currentItem;
		if (item) {
			if (item.status == AVPlayerItemStatusFailed && item.error) {
				errMsg = item.error.localizedDescription ?: @"playback failed";
			}
			CMTime ct = [self.player currentTime];
			if (CMTIME_IS_NUMERIC(ct) && ct.timescale > 0) {
				pos = CMTimeGetSeconds(ct);
				if (!isfinite(pos) || pos < 0) pos = 0.0;
			}
			CMTime dt = item.duration;
			if (CMTIME_IS_NUMERIC(dt) && dt.timescale > 0) {
				double d = CMTimeGetSeconds(dt);
				if (isfinite(d) && d > 0) dur = d;
			}
		}
		if (dur > 0.2 && pos >= dur - 0.15 && self.isPlaying) {
			if (self.loopPlay) {
				[self.player seekToTime:kCMTimeZero];
				[self.player play];
			} else if (self.keepOpen) {
				[self.player pause];
				self.isPlaying = NO;
				self.isEnded = YES;
			} else {
				self.allowClose = YES;
				[[NSApplication sharedApplication] terminate:nil];
				return;
			}
		}
		NSDictionary *dict = @{
			@"active": @YES,
			@"playing": @(self.isPlaying),
			@"ended": @(self.isEnded),
			@"volume": @((int)lround(self.player.volume * 100.0)),
			@"muted": @(self.player.muted),
			@"position_sec": @(round(pos * 100.0) / 100.0),
			@"duration_sec": @(round(dur * 100.0) / 100.0),
			@"error": errMsg,
		};
		NSData *data = [NSJSONSerialization dataWithJSONObject:dict options:0 error:nil];
		if (data) {
			[data writeToFile:self.statusPath atomically:YES];
		}
	}
}

- (void)tick:(NSTimer *)timer {
	@autoreleasepool {
		NSData *raw = [NSData dataWithContentsOfFile:self.cmdPath];
		if (raw && raw.length > 0) {
			NSDictionary *c = [NSJSONSerialization JSONObjectWithData:raw options:0 error:nil];
			if ([c isKindOfClass:[NSDictionary class]]) {
				long long seq = [c[@"seq"] longLongValue];
				if (seq > self.lastSeq) {
					self.lastSeq = seq;
					NSString *op = c[@"op"];
					if ([op isEqualToString:@"pause"]) {
						[self.player pause];
						self.isPlaying = NO;
					} else if ([op isEqualToString:@"resume"]) {
						self.isEnded = NO;
						[self.player play];
						self.isPlaying = YES;
					} else if ([op isEqualToString:@"volume"]) {
						float v = [c[@"volume"] floatValue] / 100.0f;
						if (v < 0.0f) v = 0.0f;
						if (v > 1.0f) v = 1.0f;
						self.player.volume = v;
					} else if ([op isEqualToString:@"mute"]) {
						self.player.muted = [c[@"muted"] boolValue];
					} else if ([op isEqualToString:@"seek"]) {
						double target = [c[@"abs"] doubleValue];
						double delta = [c[@"delta"] doubleValue];
						if (delta != 0.0) {
							CMTime ct = [self.player currentTime];
							double cur = CMTIME_IS_NUMERIC(ct) ? CMTimeGetSeconds(ct) : 0.0;
							if (!isfinite(cur) || cur < 0) cur = 0.0;
							target = cur + delta;
						}
						if (target < 0.0) target = 0.0;
						[self.player seekToTime:CMTimeMakeWithSeconds(target, 600)];
					} else if ([op isEqualToString:@"stop"]) {
						self.allowClose = YES;
						[self.player pause];
						[[NSApplication sharedApplication] terminate:nil];
						return;
					}
				}
			}
		}
		[self writeStatus];
	}
}

@end

static void nodunoRunMacMediaHost(
	const char *cSrc, const char *cTitle, const char *cCmdPath, const char *cStatusPath,
	int isAudio, int locked, int fullscreen, int keepOpen, int loopPlay, int initVol, int initMuted
) {
	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyAccessory];

		NSString *src = [NSString stringWithUTF8String:cSrc];
		NSURL *url = nil;
		if ([src hasPrefix:@"http://"] || [src hasPrefix:@"https://"]) {
			url = [NSURL URLWithString:src];
		} else {
			url = [NSURL fileURLWithPath:src];
		}

		AVPlayer *player = [AVPlayer playerWithURL:url];
		float v = (float)initVol / 100.0f;
		if (v < 0.0f) v = 0.0f;
		if (v > 1.0f) v = 1.0f;
		player.volume = v;
		player.muted = (initMuted != 0);

		NodunoMediaHostDelegate *del = [[NodunoMediaHostDelegate alloc] init];
		del.player = player;
		del.cmdPath = [NSString stringWithUTF8String:cCmdPath];
		del.statusPath = [NSString stringWithUTF8String:cStatusPath];
		del.locked = (locked != 0);
		del.keepOpen = (keepOpen != 0);
		del.loopPlay = (loopPlay != 0);
		del.isPlaying = YES;
		del.isEnded = NO;
		del.allowClose = NO;
		del.lastSeq = 0;

		if (!isAudio) {
			NSRect screenRect = [[NSScreen mainScreen] frame];
			NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable;
			NSRect rect = NSMakeRect(160, 140, 960, 540);
			if (fullscreen) {
				style = NSWindowStyleMaskBorderless;
				rect = screenRect;
			} else if (locked) {
				style = NSWindowStyleMaskTitled;
			}
			NSWindow *win = [[NodunoMediaWindow alloc] initWithContentRect:rect
				styleMask:style
				backing:NSBackingStoreBuffered
				defer:NO];
			win.title = [NSString stringWithUTF8String:cTitle];
			win.backgroundColor = [NSColor blackColor];
			win.delegate = del;
			if (fullscreen) {
				win.level = NSScreenSaverWindowLevel;
				win.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
			} else if (locked) {
				win.level = NSFloatingWindowLevel;
			}
			win.contentView.wantsLayer = YES;
			AVPlayerLayer *layer = [AVPlayerLayer playerLayerWithPlayer:player];
			layer.frame = win.contentView.bounds;
			layer.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
			layer.videoGravity = AVLayerVideoGravityResizeAspect;
			[win.contentView.layer addSublayer:layer];
			[win makeKeyAndOrderFront:nil];
			[app activateIgnoringOtherApps:YES];
			del.window = win;
		}

		[NSTimer scheduledTimerWithTimeInterval:0.1 target:del selector:@selector(tick:) userInfo:nil repeats:YES];
		[player play];
		[del writeStatus];
		[app run];
	}
}
*/
import "C"

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"noduno/internal/protocol"
)

type macMediaHostConfig struct {
	Source        string `json:"source"`
	Title         string `json:"title"`
	CmdPath       string `json:"cmd_path"`
	StatusPath    string `json:"status_path"`
	IsAudio       bool   `json:"is_audio"`
	Locked        bool   `json:"locked"`
	Fullscreen    bool   `json:"fullscreen"`
	KeepOpenAtEnd bool   `json:"keep_open_at_end"`
	Loop          bool   `json:"loop"`
	Volume        int    `json:"volume"`
	Muted         bool   `json:"muted"`
}

func runMediaHost(cfgPath string) {
	runtime.LockOSThread()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var cfg macMediaHostConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.Source == "" {
		return
	}
	cSrc := C.CString(cfg.Source)
	cTitle := C.CString(cfg.Title)
	cCmd := C.CString(cfg.CmdPath)
	cSt := C.CString(cfg.StatusPath)
	defer C.free(unsafe.Pointer(cSrc))
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cCmd))
	defer C.free(unsafe.Pointer(cSt))

	b2i := func(v bool) C.int {
		if v {
			return 1
		}
		return 0
	}
	C.nodunoRunMacMediaHost(
		cSrc, cTitle, cCmd, cSt,
		b2i(cfg.IsAudio), b2i(cfg.Locked), b2i(cfg.Fullscreen),
		b2i(cfg.KeepOpenAtEnd), b2i(cfg.Loop),
		C.int(cfg.Volume), b2i(cfg.Muted),
	)
}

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
				Error       string  `json:"error"`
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
				p.state.Error = live.Error
				p.mu.Unlock()
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}
