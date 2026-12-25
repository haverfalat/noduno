//go:build darwin && cgo

package lock

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#import <pthread.h>
#import <stdlib.h>

static NSMutableArray<NSImageView *> *nodunoDemoImageViews = nil;
static pthread_mutex_t nodunoDemoFrameMu = PTHREAD_MUTEX_INITIALIZER;
static NSData *nodunoDemoPendingData = nil;
static int nodunoDemoRenderQueued = 0;

static CGEventRef nodunoDemoTapCB(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *refcon) {
	if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
		return event;
	}
	int64_t ud = CGEventGetIntegerValueField(event, kCGEventSourceUserData);
	if (ud == 0x4E4F4455) {
		return event;
	}
	return NULL;
}

static void nodunoStartDarwinDemoViewer(int fullscreen, const char *titleUtf8) {
	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyAccessory];

		NSString *title = (titleUtf8 && titleUtf8[0]) ? [NSString stringWithUTF8String:titleUtf8] : @"Remote";
		nodunoDemoImageViews = [NSMutableArray array];
		NSMutableArray<NSWindow *> *wins = [NSMutableArray array];

		if (fullscreen) {
			for (NSScreen *scr in [NSScreen screens]) {
				NSRect frame = [scr frame];
				NSWindow *w = [[NSWindow alloc] initWithContentRect:frame
														  styleMask:NSWindowStyleMaskBorderless
															backing:NSBackingStoreBuffered
															  defer:NO];
				[w setLevel:CGShieldingWindowLevel()];
				[w setCollectionBehavior:NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorStationary];
				[w setBackgroundColor:[NSColor blackColor]];
				[w setOpaque:YES];

				NSView *cv = [w contentView];
				NSImageView *iv = [[NSImageView alloc] initWithFrame:[cv bounds]];
				[iv setAutoresizingMask:(NSViewWidthSizable | NSViewHeightSizable)];
				[iv setImageScaling:NSImageScaleProportionallyUpOrDown];
				[cv addSubview:iv];
				[nodunoDemoImageViews addObject:iv];

				[w orderFrontRegardless];
				[wins addObject:w];
			}
			[app activateIgnoringOtherApps:YES];
			CFMachPortRef tap = CGEventTapCreate(
				kCGHIDEventTap,
				kCGHeadInsertEventTap,
				kCGEventTapOptionDefault,
				kCGEventMaskForAllEvents,
				nodunoDemoTapCB,
				NULL
			);
			if (tap) {
				CFRunLoopSourceRef src = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0);
				CFRunLoopAddSource(CFRunLoopGetCurrent(), src, kCFRunLoopCommonModes);
				CGEventTapEnable(tap, true);
				CFRelease(src);
			}
		} else {
			NSScreen *scr = [NSScreen mainScreen];
			NSRect frame = scr ? [scr frame] : NSMakeRect(0, 0, 1280, 720);
			NSRect winRect = NSMakeRect(frame.origin.x + 120, frame.origin.y + 120, 960, 560);
			NSWindow *w = [[NSWindow alloc] initWithContentRect:winRect
													  styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable | NSWindowStyleMaskMiniaturizable)
														backing:NSBackingStoreBuffered
														  defer:NO];
			[w setLevel:NSFloatingWindowLevel];
			[w setTitle:title];
			[w setBackgroundColor:[NSColor blackColor]];
			[w setOpaque:YES];

			NSView *cv = [w contentView];
			NSImageView *iv = [[NSImageView alloc] initWithFrame:[cv bounds]];
			[iv setAutoresizingMask:(NSViewWidthSizable | NSViewHeightSizable)];
			[iv setImageScaling:NSImageScaleProportionallyUpOrDown];
			[cv addSubview:iv];
			[nodunoDemoImageViews addObject:iv];

			[w orderFrontRegardless];
			[wins addObject:w];
		}
		[app run];
	}
}

static void nodunoUpdateDarwinDemoFrame(const void *bytes, int length) {
	if (!bytes || length <= 0) return;
	NSData *data = [[NSData alloc] initWithBytes:bytes length:(NSUInteger)length];
	pthread_mutex_lock(&nodunoDemoFrameMu);
	if (nodunoDemoPendingData) {
		[nodunoDemoPendingData release];
	}
	nodunoDemoPendingData = data;
	int shouldDispatch = !nodunoDemoRenderQueued;
	nodunoDemoRenderQueued = 1;
	pthread_mutex_unlock(&nodunoDemoFrameMu);
	if (!shouldDispatch) return;

	dispatch_async(dispatch_get_main_queue(), ^{
		pthread_mutex_lock(&nodunoDemoFrameMu);
		NSData *latest = nodunoDemoPendingData;
		nodunoDemoPendingData = nil;
		nodunoDemoRenderQueued = 0;
		pthread_mutex_unlock(&nodunoDemoFrameMu);
		if (latest && nodunoDemoImageViews && [nodunoDemoImageViews count] > 0) {
			NSImage *img = [[NSImage alloc] initWithData:latest];
			if (img) {
				for (NSImageView *iv in nodunoDemoImageViews) {
					[iv setImage:img];
				}
				[img release];
			}
		}
		if (latest) [latest release];
	});
}
*/
import "C"

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"unsafe"

	"noduno/pkg/protocol"
)

var (
	demoDarwinMu    sync.Mutex
	demoDarwinCmd   *exec.Cmd
	demoDarwinStdin io.WriteCloser
)

func RunDarwinViewer() {
	runtime.LockOSThread()
	fs := 0
	if os.Getenv("NODUNO_DEMO_FULLSCREEN") == "1" {
		fs = 1
	}
	title := os.Getenv("NODUNO_DEMO_TITLE")
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))

	go func() {
		var hdr [4]byte
		var buf []byte
		for {
			if _, err := io.ReadFull(os.Stdin, hdr[:]); err != nil {
				os.Exit(0)
			}
			sz := binary.BigEndian.Uint32(hdr[:])
			if sz == 0 || sz > 16<<20 {
				continue
			}
			if cap(buf) < int(sz) {
				buf = make([]byte, sz)
			}
			frame := buf[:sz]
			if _, err := io.ReadFull(os.Stdin, frame); err != nil {
				os.Exit(0)
			}
			C.nodunoUpdateDarwinDemoFrame(unsafe.Pointer(&frame[0]), C.int(sz))
		}
	}()

	C.nodunoStartDarwinDemoViewer(C.int(fs), cTitle)
}

func StartViewer(cfg protocol.DemoConfig) error {
	_ = StopViewer()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "-demo-viewer")
	fsVal := "0"
	if cfg.Mode == "fullscreen" {
		fsVal = "1"
	}
	cmd.Env = append(os.Environ(),
		"NODUNO_DEMO_FULLSCREEN="+fsVal,
		"NODUNO_DEMO_TITLE="+cfg.Title,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	demoDarwinMu.Lock()
	demoDarwinCmd = cmd
	demoDarwinStdin = stdin
	demoDarwinMu.Unlock()
	return nil
}

func PushFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	demoDarwinMu.Lock()
	w := demoDarwinStdin
	demoDarwinMu.Unlock()
	if w == nil {
		return nil
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(jpegBytes)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(jpegBytes)
	return err
}

func StopViewer() error {
	demoDarwinMu.Lock()
	w := demoDarwinStdin
	cmd := demoDarwinCmd
	demoDarwinStdin = nil
	demoDarwinCmd = nil
	demoDarwinMu.Unlock()
	if w != nil {
		_ = w.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	return nil
}
