//go:build darwin && cgo

package lock

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#import <stdlib.h>

static CGEventRef nodunoLockTapCB(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *refcon) {
	if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
		return event;
	}
	// Allow events tagged by Noduno remote control or synthetic sources if tagged.
	int64_t ud = CGEventGetIntegerValueField(event, kCGEventSourceUserData);
	if (ud == 0x4E4F4455) {
		return event;
	}
	return NULL;
}

static void nodunoRunDarwinLockOverlay(int lockScreen, int lockInput, int blackout, const char *msgUtf8) {
	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyAccessory];

		NSString *msgStr = msgUtf8 && msgUtf8[0] ? [NSString stringWithUTF8String:msgUtf8] : @"This workstation has been locked by your administrator.";
		NSMutableArray<NSWindow *> *wins = [NSMutableArray array];

		if (lockScreen || blackout) {
			NSColor *bg = blackout
				? [NSColor blackColor]
				: [NSColor colorWithSRGBRed:0.043 green:0.059 blue:0.090 alpha:1.0];
			NSColor *fg = [NSColor colorWithSRGBRed:0.973 green:0.980 blue:0.988 alpha:1.0];
			NSColor *sub = [NSColor colorWithSRGBRed:0.580 green:0.639 blue:0.722 alpha:1.0];

			for (NSScreen *scr in [NSScreen screens]) {
				NSRect frame = [scr frame];
				NSWindow *w = [[NSWindow alloc] initWithContentRect:frame
														  styleMask:NSWindowStyleMaskBorderless
															backing:NSBackingStoreBuffered
															  defer:NO];
				[w setLevel:CGShieldingWindowLevel()];
				[w setCollectionBehavior:NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorStationary];
				[w setBackgroundColor:bg];
				[w setOpaque:YES];
				[w setIgnoresMouseEvents:NO];

				if (!blackout) {
					NSView *content = [w contentView];
					CGFloat cw = frame.size.width;
					CGFloat ch = frame.size.height;

					NSTextField *iconLbl = [[NSTextField alloc] initWithFrame:NSMakeRect(0, ch/2 + 40, cw, 72)];
					[iconLbl setBezeled:NO];
					[iconLbl setDrawsBackground:NO];
					[iconLbl setEditable:NO];
					[iconLbl setSelectable:NO];
					[iconLbl setAlignment:NSTextAlignmentCenter];
					[iconLbl setFont:[NSFont systemFontOfSize:56]];
					[iconLbl setStringValue:@"🔒"];
					[content addSubview:iconLbl];

					NSTextField *titleLbl = [[NSTextField alloc] initWithFrame:NSMakeRect(40, ch/2 - 12, cw - 80, 44)];
					[titleLbl setBezeled:NO];
					[titleLbl setDrawsBackground:NO];
					[titleLbl setEditable:NO];
					[titleLbl setSelectable:NO];
					[titleLbl setAlignment:NSTextAlignmentCenter];
					[titleLbl setTextColor:fg];
					[titleLbl setFont:[NSFont boldSystemFontOfSize:30]];
					[titleLbl setStringValue:@"Screen Locked"];
					[content addSubview:titleLbl];

					NSTextField *msgLbl = [[NSTextField alloc] initWithFrame:NSMakeRect(80, ch/2 - 96, cw - 160, 72)];
					[msgLbl setBezeled:NO];
					[msgLbl setDrawsBackground:NO];
					[msgLbl setEditable:NO];
					[msgLbl setSelectable:NO];
					[msgLbl setAlignment:NSTextAlignmentCenter];
					[msgLbl setTextColor:sub];
					[msgLbl setFont:[NSFont systemFontOfSize:18]];
					[msgLbl setStringValue:msgStr];
					[content addSubview:msgLbl];
				}

				[w orderFrontRegardless];
				[wins addObject:w];
			}
			[app activateIgnoringOtherApps:YES];
		}

		if (lockInput || blackout) {
			CFMachPortRef tap = CGEventTapCreate(
				kCGHIDEventTap,
				kCGHeadInsertEventTap,
				kCGEventTapOptionDefault,
				kCGEventMaskForAllEvents,
				nodunoLockTapCB,
				NULL
			);
			if (tap) {
				CFRunLoopSourceRef src = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0);
				CFRunLoopAddSource(CFRunLoopGetCurrent(), src, kCFRunLoopCommonModes);
				CGEventTapEnable(tap, true);
				CFRelease(src);
			}
		}

		[app run];
	}
}
*/
import "C"

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"noduno/pkg/protocol"
)

const darwinPFLockPath = "/tmp/noduno_lock.pf"

var (
	darwinLockOverlayMu  sync.Mutex
	darwinLockOverlayCmd *exec.Cmd
	darwinPrevMonitorOff bool
)

func resetPlatformLockOnStartup() {
	if _, err := os.Stat(darwinPFLockPath); err == nil {
		_ = exec.Command("pfctl", "-f", "/etc/pf.conf").Run()
		_ = os.Remove(darwinPFLockPath)
	}
	_ = exec.Command("pkill", "-f", "-lock-overlay").Run()
	_ = exec.Command("pkill", "-f", "-demo-viewer").Run()
}

func RunDarwinOverlay() {
	runtime.LockOSThread()
	parentPID := os.Getppid()
	go func() {
		t := time.NewTicker(1 * time.Second)
		defer t.Stop()
		for range t.C {
			if os.Getppid() != parentPID || os.Getppid() <= 1 {
				os.Exit(0)
			}
		}
	}()
	lockScreen := 0
	if os.Getenv("NODUNO_LOCK_SCREEN") == "1" {
		lockScreen = 1
	}
	lockInput := 0
	if os.Getenv("NODUNO_LOCK_INPUT") == "1" {
		lockInput = 1
	}
	blackout := 0
	if os.Getenv("NODUNO_LOCK_BLACKOUT") == "1" {
		blackout = 1
	}
	msg := os.Getenv("NODUNO_LOCK_MSG")
	cMsg := C.CString(msg)
	defer C.free(unsafe.Pointer(cMsg))
	C.nodunoRunDarwinLockOverlay(C.int(lockScreen), C.int(lockInput), C.int(blackout), cMsg)
}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {

	if st.InternetDisabled {
		if os.Geteuid() != 0 {
			return fmt.Errorf("internet lock on macOS requires root/LaunchDaemon privileges")
		}
		if len(allowedAPI) == 0 {
			return fmt.Errorf("refusing to disable internet: unable to resolve Noduno API server IP")
		}
		var ipStrs []string
		for _, ip := range allowedAPI {
			if ip != nil {
				ipStrs = append(ipStrs, ip.String())
			}
		}
		pfRules := fmt.Sprintf(
			"include \"/etc/pf.conf\"\n"+
				"pass out quick on lo0 all\n"+
				"pass out quick inet proto { tcp, udp } from any to { %s }\n"+
				"block drop out quick inet all\n"+
				"block drop out quick inet6 all\n",
			strings.Join(ipStrs, ", "),
		)
		if err := os.WriteFile(darwinPFLockPath, []byte(pfRules), 0600); err != nil {
			return err
		}
		_ = exec.Command("pfctl", "-e").Run()
		if out, err := exec.Command("pfctl", "-f", darwinPFLockPath).CombinedOutput(); err != nil {
			return fmt.Errorf("pfctl failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	} else {
		if _, err := os.Stat(darwinPFLockPath); err == nil {
			_ = exec.Command("pfctl", "-f", "/etc/pf.conf").Run()
			_ = os.Remove(darwinPFLockPath)
		}
	}

	darwinLockOverlayMu.Lock()
	if darwinLockOverlayCmd != nil && darwinLockOverlayCmd.Process != nil {
		_ = darwinLockOverlayCmd.Process.Kill()
		_, _ = darwinLockOverlayCmd.Process.Wait()
		darwinLockOverlayCmd = nil
	}
	if st.ScreenLocked || st.InputLocked || st.MonitorOff {
		exe, err := os.Executable()
		if err != nil {
			darwinLockOverlayMu.Unlock()
			return err
		}
		cmd := exec.Command(exe, "-lock-overlay")
		env := append(os.Environ(),
			"NODUNO_LOCK_MSG="+st.LockMessage,
		)
		if st.ScreenLocked {
			env = append(env, "NODUNO_LOCK_SCREEN=1")
		} else {
			env = append(env, "NODUNO_LOCK_SCREEN=0")
		}
		if st.InputLocked || st.MonitorOff {
			env = append(env, "NODUNO_LOCK_INPUT=1")
		} else {
			env = append(env, "NODUNO_LOCK_INPUT=0")
		}
		if st.MonitorOff {
			env = append(env, "NODUNO_LOCK_BLACKOUT=1")
		} else {
			env = append(env, "NODUNO_LOCK_BLACKOUT=0")
		}
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			darwinLockOverlayMu.Unlock()
			return err
		}
		darwinLockOverlayCmd = cmd
	}

	if st.MonitorOff {
		_ = exec.Command("pmset", "displaysleepnow").Run()
	} else if darwinPrevMonitorOff {
		_ = exec.Command("caffeinate", "-u", "-t", "2").Run()
	}
	darwinPrevMonitorOff = st.MonitorOff
	darwinLockOverlayMu.Unlock()

	return nil
}
