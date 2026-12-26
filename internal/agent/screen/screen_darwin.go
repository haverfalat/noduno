//go:build darwin && cgo

package screen

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework ApplicationServices
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <ApplicationServices/ApplicationServices.h>
#include <dlfcn.h>
#include <stdlib.h>
#include <string.h>

static int nodunoAXTrusted(void) {
	return AXIsProcessTrusted() ? 1 : 0;
}

typedef CGImageRef (*cgDisplayCreateImageFn)(CGDirectDisplayID);

static CGImageRef nodunoDisplayImage(CGDirectDisplayID id) {
	static cgDisplayCreateImageFn fn = NULL;
	static int initialized = 0;
	if (!initialized) {
		initialized = 1;
		void *h = dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", RTLD_LAZY);
		if (h) fn = (cgDisplayCreateImageFn)dlsym(h, "CGDisplayCreateImage");
	}
	if (!fn) return NULL;
	return fn(id);
}

static int nodunoListDisplays(uint32_t *ids, int maxCount, int *bounds, int *primary) {
	CGDirectDisplayID arr[16];
	uint32_t count = 0;
	if (CGGetActiveDisplayList(16, arr, &count) != kCGErrorSuccess) return 0;
	if ((int)count > maxCount) count = maxCount;
	CGDirectDisplayID mainID = CGMainDisplayID();
	for (uint32_t i = 0; i < count; i++) {
		ids[i] = arr[i];
		CGRect r = CGDisplayBounds(arr[i]);
		bounds[i*4+0] = (int)r.origin.x;
		bounds[i*4+1] = (int)r.origin.y;
		bounds[i*4+2] = (int)r.size.width;
		bounds[i*4+3] = (int)r.size.height;
		primary[i] = (arr[i] == mainID) ? 1 : 0;
	}
	return (int)count;
}

static void nodunoPixelSize(uint32_t displayID, int *w, int *h) {
 CGDisplayModeRef mode = CGDisplayCopyDisplayMode((CGDirectDisplayID)displayID);
 if (!mode) return;
 *w = (int)CGDisplayModeGetPixelWidth(mode);
 *h = (int)CGDisplayModeGetPixelHeight(mode);
 CGDisplayModeRelease(mode);
}

static CGColorSpaceRef nodunoRGBColorSpace(void) {
	static CGColorSpaceRef cs = NULL;
	if (!cs) cs = CGColorSpaceCreateDeviceRGB();
	return cs;
}

static int nodunoCaptureRGBA(uint32_t displayID, int dstW, int dstH, unsigned char *out) {
	CGDirectDisplayID did = displayID ? (CGDirectDisplayID)displayID : CGMainDisplayID();
	CGImageRef img = nodunoDisplayImage(did);
	if (!img) return 0;
	CGColorSpaceRef cs = nodunoRGBColorSpace();
	if (!cs) { CGImageRelease(img); return 0; }
	CGContextRef ctx = CGBitmapContextCreate(out, (size_t)dstW, (size_t)dstH, 8, (size_t)dstW * 4, cs,
		kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big);
	if (!ctx) { CGImageRelease(img); return 0; }
	CGContextSetInterpolationQuality(ctx, kCGInterpolationLow);
	CGContextDrawImage(ctx, CGRectMake(0, 0, dstW, dstH), img);
	CGContextRelease(ctx);
	CGImageRelease(img);
	return 1;
}

static void nodunoPostMouse(int kind, double x, double y, int button, int clickState) {
	CGEventType type = kCGEventMouseMoved;
	CGMouseButton btn = kCGMouseButtonLeft;
	if (button == 1) btn = kCGMouseButtonRight;
	else if (button == 2) btn = kCGMouseButtonCenter;

	CGPoint pt = CGPointMake(x, y);
	if (kind == 1) {
		type = (btn == kCGMouseButtonRight) ? kCGEventRightMouseDown : (btn == kCGMouseButtonCenter ? kCGEventOtherMouseDown : kCGEventLeftMouseDown);
	} else if (kind == 2) {
		type = (btn == kCGMouseButtonRight) ? kCGEventRightMouseUp : (btn == kCGMouseButtonCenter ? kCGEventOtherMouseUp : kCGEventLeftMouseUp);
	} else if (kind == 3) {
		type = (btn == kCGMouseButtonRight) ? kCGEventRightMouseDragged : (btn == kCGMouseButtonCenter ? kCGEventOtherMouseDragged : kCGEventLeftMouseDragged);
	}
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (src) {
		CGEventSourceSetLocalEventsSuppressionInterval(src, 0.0);
	}
	CGEventRef ev = CGEventCreateMouseEvent(src, type, pt, btn);
	if (ev) {
		if (kind == 1 || kind == 2) {
			CGEventSetIntegerValueField(ev, kCGMouseEventClickState, clickState > 0 ? clickState : 1);
		}
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
	if (src) CFRelease(src);
}

static void nodunoPostScroll(int32_t dx, int32_t dy) {
	CGEventRef ev = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 2, dy, dx);
	if (ev) {
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
}

static void nodunoPostKey(uint16_t keycode, int down, uint64_t flags) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (src) {
		CGEventSourceSetLocalEventsSuppressionInterval(src, 0.0);
	}
	CGEventRef ev = CGEventCreateKeyboardEvent(src, (CGKeyCode)keycode, down != 0);
	if (ev) {
		if (flags != 0) CGEventSetFlags(ev, (CGEventFlags)flags);
		CGEventPost(kCGHIDEventTap, ev);
		CFRelease(ev);
	}
	if (src) CFRelease(src);
}

static void nodunoPostUnicode(const UniChar *chars, int len) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (src) {
		CGEventSourceSetLocalEventsSuppressionInterval(src, 0.0);
	}
	CGEventRef down = CGEventCreateKeyboardEvent(src, 0, true);
	CGEventRef up = CGEventCreateKeyboardEvent(src, 0, false);
	if (down && up) {
		CGEventKeyboardSetUnicodeString(down, (UniCharCount)len, chars);
		CGEventKeyboardSetUnicodeString(up, (UniCharCount)len, chars);
		CGEventPost(kCGHIDEventTap, down);
		CGEventPost(kCGHIDEventTap, up);
	}
	if (down) CFRelease(down);
	if (up) CFRelease(up);
	if (src) CFRelease(src);
}
*/
import "C"

import (
	"fmt"
	"image"
	"math"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"noduno/pkg/protocol"
)

var (
	macMouseDown    sync.Mutex
	macPressedBtn   = -1
	macLastClickAt  time.Time
	macLastClickX   float64
	macLastClickY   float64
	macLastClickBtn = -1
	macClickCount   = 0
	macCapMu        sync.Mutex
	macCapBufs      [2]*image.RGBA
	macCapSlot      int
)

func nextMacCapRGBA(w, h int) *image.RGBA {
	macCapMu.Lock()
	defer macCapMu.Unlock()
	macCapSlot ^= 1
	img := macCapBufs[macCapSlot]
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		macCapBufs[macCapSlot] = img
	}
	return img
}

func platformIsHeadless() bool {
	return len(ListDisplays()) == 0
}

func screenInputTrusted() bool {
	return C.nodunoAXTrusted() != 0
}

func ListDisplays() []protocol.Display {
	var ids [16]C.uint32_t
	var bounds [64]C.int
	var primary [16]C.int
	n := int(C.nodunoListDisplays(&ids[0], 16, &bounds[0], &primary[0]))
	out := make([]protocol.Display, 0, n)
	for i := 0; i < n; i++ {
		label := fmt.Sprintf("Display %d", i+1)
		if primary[i] != 0 {
			label += " (Primary)"
		}
		out = append(out, protocol.Display{
			ID:        int(ids[i]),
			Name:      label,
			X:         int(bounds[i*4+0]),
			Y:         int(bounds[i*4+1]),
			Width:     int(bounds[i*4+2]),
			Height:    int(bounds[i*4+3]),
			Primary:   primary[i] != 0,
			Connected: true,
		})
	}
	return out
}

func displayBounds(displayID int) (int, int, int, int, int) {
	var ids [16]C.uint32_t
	var bounds [64]C.int
	var primary [16]C.int
	n := int(C.nodunoListDisplays(&ids[0], 16, &bounds[0], &primary[0]))
	for i := 0; i < n; i++ {
		if int(ids[i]) == displayID || (displayID == 0 && primary[i] != 0) {
			return int(ids[i]), int(bounds[i*4+0]), int(bounds[i*4+1]), int(bounds[i*4+2]), int(bounds[i*4+3])
		}
	}
	if n > 0 {
		return int(ids[0]), int(bounds[0]), int(bounds[1]), int(bounds[2]), int(bounds[3])
	}
	return displayID, 0, 0, 1280, 720
}

func CaptureDisplay(displayID int, scale float64) (image.Image, error) {
	did, _, _, w, h := displayBounds(displayID)
	if scale == 1 {
		var pw, ph C.int
		C.nodunoPixelSize(C.uint32_t(did), &pw, &ph)
		if pw > 0 && ph > 0 {
			w, h = int(pw), int(ph)
		}
	}
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("display %d unavailable", displayID)
	}
	dw := max(1, int(float64(w)*scale))
	dh := max(1, int(float64(h)*scale))
	img := nextMacCapRGBA(dw, dh)
	if C.nodunoCaptureRGBA(C.uint32_t(did), C.int(dw), C.int(dh), (*C.uchar)(unsafe.Pointer(&img.Pix[0]))) == 0 {
		return nil, fmt.Errorf("screen capture permission required")
	}
	return img, nil
}

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	_, ox, oy, w, h := displayBounds(displayID)
	x := float64(ox) + nx*float64(w)
	y := float64(oy) + ny*float64(h)
	btn := 0
	if button == "right" {
		btn = 1
	} else if button == "middle" {
		btn = 2
	}
	macMouseDown.Lock()
	defer macMouseDown.Unlock()
	switch action {
	case "move":
		kind := 0
		if macPressedBtn >= 0 {
			kind = 3
			btn = macPressedBtn
		}
		C.nodunoPostMouse(C.int(kind), C.double(x), C.double(y), C.int(btn), 0)
	case "down":
		now := time.Now()
		if btn == macLastClickBtn && now.Sub(macLastClickAt) < 500*time.Millisecond && math.Abs(x-macLastClickX) <= 6 && math.Abs(y-macLastClickY) <= 6 {
			macClickCount++
			if macClickCount > 3 {
				macClickCount = 1
			}
		} else {
			macClickCount = 1
		}
		macLastClickAt = now
		macLastClickX = x
		macLastClickY = y
		macLastClickBtn = btn
		macPressedBtn = btn
		C.nodunoPostMouse(1, C.double(x), C.double(y), C.int(btn), C.int(macClickCount))
	case "up":
		cs := macClickCount
		if cs < 1 {
			cs = 1
		}
		macPressedBtn = -1
		C.nodunoPostMouse(2, C.double(x), C.double(y), C.int(btn), C.int(cs))
	case "click":
		C.nodunoPostMouse(1, C.double(x), C.double(y), C.int(btn), 1)
		C.nodunoPostMouse(2, C.double(x), C.double(y), C.int(btn), 1)
	case "dblclick":
		C.nodunoPostMouse(1, C.double(x), C.double(y), C.int(btn), 1)
		C.nodunoPostMouse(2, C.double(x), C.double(y), C.int(btn), 1)
		C.nodunoPostMouse(1, C.double(x), C.double(y), C.int(btn), 2)
		C.nodunoPostMouse(2, C.double(x), C.double(y), C.int(btn), 2)
	}
}

func screenScroll(_ int, _, _, dx, dy float64) {
	C.nodunoPostScroll(C.int32_t(dx), C.int32_t(dy))
}

var darwinKeyCodes = map[string]uint16{
	"Return": 36, "Enter": 36, "Tab": 48, "Space": 49, "BackSpace": 51,
	"Escape": 53, "Delete": 117, "Home": 115, "End": 119, "PageUp": 116, "PageDown": 121,
	"Left": 123, "Right": 124, "Down": 125, "Up": 126,
	"LeftShift": 56, "RightShift": 60, "Shift_L": 56, "Shift_R": 60,
	"LeftControl": 59, "RightControl": 62, "Control_L": 59, "Control_R": 62,
	"LeftAlt": 58, "RightAlt": 61, "Alt_L": 58, "Alt_R": 61,
	"LeftSuper": 55, "RightSuper": 54, "Super_L": 55, "Super_R": 54, "Win": 55,
	"F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97,
	"F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111,
	"0": 29, "1": 18, "2": 19, "3": 20, "4": 21, "5": 23, "6": 22, "7": 26, "8": 28, "9": 25,
	"a": 0, "b": 11, "c": 8, "d": 2, "e": 14, "f": 3, "g": 5, "h": 4,
	"i": 34, "j": 38, "k": 40, "l": 37, "m": 46, "n": 45, "o": 31, "p": 35,
	"q": 12, "r": 15, "s": 1, "t": 17, "u": 32, "v": 9, "w": 13, "x": 7,
	"y": 16, "z": 6,
}

func darwinFlags(mods []string) C.uint64_t {
	var flags C.uint64_t
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "shift":
			flags |= C.kCGEventFlagMaskShift
		case "ctrl", "control":
			flags |= C.kCGEventFlagMaskControl
		case "alt", "option":
			flags |= C.kCGEventFlagMaskAlternate
		case "cmd", "super", "meta":
			flags |= C.kCGEventFlagMaskCommand
		}
	}
	return flags
}

func screenKey(action, key, text string, mods []string) {
	if action == "char" && text != "" {
		u16 := utf16.Encode([]rune(text))
		if len(u16) > 0 {
			C.nodunoPostUnicode((*C.UniChar)(unsafe.Pointer(&u16[0])), C.int(len(u16)))
		}
		return
	}
	code, ok := darwinKeyCodes[key]
	if !ok {
		code, ok = darwinKeyCodes[strings.ToLower(key)]
	}
	if !ok {
		return
	}
	flags := darwinFlags(mods)
	switch action {
	case "key_down":
		C.nodunoPostKey(C.ushort(code), 1, flags)
	case "key_up":
		C.nodunoPostKey(C.ushort(code), 0, flags)
	case "key":
		C.nodunoPostKey(C.ushort(code), 1, flags)
		C.nodunoPostKey(C.ushort(code), 0, flags)
	}
}

func GetClipboardText() string { text, _ := ReadClipboardText(); return text }
func ReadClipboardText() (string, error) {
	out, err := exec.Command("pbpaste").Output()
	return string(out), err
}

func SetClipboardText(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
