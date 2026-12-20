//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreGraphics -framework ImageIO -framework CoreFoundation -framework AppKit -framework ScreenCaptureKit

#import <CoreGraphics/CoreGraphics.h>
#import <ImageIO/ImageIO.h>
#import <CoreFoundation/CoreFoundation.h>
#import <AppKit/AppKit.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dlfcn.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef CGImageRef (*nodunoCGDisplayCreateImageFn)(CGDirectDisplayID);
typedef CGImageRef (*nodunoCGWindowListCreateImageFn)(CGRect, CGWindowListOption, CGWindowID, CGWindowImageOption);

static void *nodunoCGHandle(void) {
	static void *h = NULL;
	static int init = 0;
	if (!init) {
		init = 1;
		h = dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", RTLD_LAZY);
	}
	return h;
}

static int nodunoHasScreenPerm(void) {
	return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

static int nodunoRequestScreenPerm(void) {
	return CGRequestScreenCaptureAccess() ? 1 : 0;
}

static pthread_mutex_t nodunoSCKMu = PTHREAD_MUTEX_INITIALIZER;
static int nodunoSCKKeyIsWin = -1;
static uint32_t nodunoSCKKeyID = 0;
static SCContentFilter *nodunoSCKCachedFilter = nil;
static size_t nodunoSCKBaseW = 0;
static size_t nodunoSCKBaseH = 0;

static void nodunoInvalidateSCKCache(void) {
	pthread_mutex_lock(&nodunoSCKMu);
	if (nodunoSCKCachedFilter) {
		[nodunoSCKCachedFilter release];
		nodunoSCKCachedFilter = nil;
	}
	nodunoSCKKeyIsWin = -1;
	nodunoSCKKeyID = 0;
	nodunoSCKBaseW = 0;
	nodunoSCKBaseH = 0;
	pthread_mutex_unlock(&nodunoSCKMu);
}

static CGImageRef nodunoCaptureViaSCK(int isWindow, uint32_t targetID, int maxWidth) {
	if (@available(macOS 14.0, *)) {
		if (!NSClassFromString(@"SCScreenshotManager") || !NSClassFromString(@"SCShareableContent")) {
			return NULL;
		}
		if (!isWindow && targetID == 0) {
			targetID = (uint32_t)CGMainDisplayID();
		}

		pthread_mutex_lock(&nodunoSCKMu);
		SCContentFilter *filter = nil;
		size_t baseW = nodunoSCKBaseW;
		size_t baseH = nodunoSCKBaseH;
		if (nodunoSCKCachedFilter && nodunoSCKKeyIsWin == isWindow && nodunoSCKKeyID == targetID) {
			filter = [nodunoSCKCachedFilter retain];
		}
		pthread_mutex_unlock(&nodunoSCKMu);

		if (!filter) {
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			__block SCShareableContent *content = nil;
			[SCShareableContent getShareableContentExcludingDesktopWindows:NO
			                                           onScreenWindowsOnly:YES
			                                             completionHandler:^(SCShareableContent *sc, NSError *err) {
				if (!err && sc) content = [sc retain];
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
			dispatch_release(sem);
			if (!content) return NULL;

			double scale = 1.0;
			CGDirectDisplayID scaleDID = (!isWindow && targetID != 0) ? (CGDirectDisplayID)targetID : CGMainDisplayID();
			CGRect bounds = CGDisplayBounds(scaleDID);
			if (bounds.size.width > 0) {
				double s = (double)CGDisplayPixelsWide(scaleDID) / bounds.size.width;
				if (s >= 1.0 && s <= 4.0) scale = s;
			}

			if (isWindow) {
				for (SCWindow *w in content.windows) {
					if ((uint32_t)w.windowID == targetID) {
						filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:w];
						baseW = (size_t)(w.frame.size.width * scale);
						baseH = (size_t)(w.frame.size.height * scale);
						break;
					}
				}
			} else {
				for (SCDisplay *d in content.displays) {
					if ((uint32_t)d.displayID == targetID) {
						filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
						baseW = (size_t)(d.width * scale);
						baseH = (size_t)(d.height * scale);
						break;
					}
				}
				if (!filter && content.displays.count > 0) {
					SCDisplay *d = content.displays[0];
					filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
					baseW = (size_t)(d.width * scale);
					baseH = (size_t)(d.height * scale);
				}
			}
			[content release];
			if (!filter) return NULL;

			pthread_mutex_lock(&nodunoSCKMu);
			if (nodunoSCKCachedFilter) [nodunoSCKCachedFilter release];
			nodunoSCKCachedFilter = [filter retain];
			nodunoSCKKeyIsWin = isWindow;
			nodunoSCKKeyID = targetID;
			nodunoSCKBaseW = baseW;
			nodunoSCKBaseH = baseH;
			pthread_mutex_unlock(&nodunoSCKMu);
		}

		SCStreamConfiguration *cfg = [[SCStreamConfiguration alloc] init];
		cfg.showsCursor = YES;
		if (baseW > 0 && baseH > 0) {
			size_t cw = baseW;
			size_t ch = baseH;
			if (maxWidth > 0 && (int)cw > maxWidth) {
				ch = (ch * (size_t)maxWidth) / cw;
				cw = (size_t)maxWidth;
				if (ch < 1) ch = 1;
			}
			cfg.width = cw;
			cfg.height = ch;
		}

		dispatch_semaphore_t imgSem = dispatch_semaphore_create(0);
		__block CGImageRef captured = NULL;
		[SCScreenshotManager captureImageWithFilter:filter
		                              configuration:cfg
		                          completionHandler:^(CGImageRef img, NSError *err) {
			if (!err && img) {
				CGImageRetain(img);
				captured = img;
			}
			dispatch_semaphore_signal(imgSem);
		}];
		dispatch_semaphore_wait(imgSem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
		dispatch_release(imgSem);
		[cfg release];
		[filter release];
		if (!captured) {
			// Window may have closed or resized; clear filter cache so next call refreshes.
			nodunoInvalidateSCKCache();
		}
		return captured;
	}
	return NULL;
}

static CGImageRef nodunoCaptureDarwinSource(int isWindow, uint32_t targetID, int maxWidth) {
	if (@available(macOS 14.0, *)) {
		// On macOS 14+, use ScreenCaptureKit exclusively so we never double-trigger legacy CG TCC prompts.
		return nodunoCaptureViaSCK(isWindow, targetID, maxWidth);
	}

	void *h = nodunoCGHandle();
	if (!h) return NULL;
	if (isWindow) {
		static nodunoCGWindowListCreateImageFn wfn = NULL;
		if (!wfn) wfn = (nodunoCGWindowListCreateImageFn)dlsym(h, "CGWindowListCreateImage");
		if (!wfn) return NULL;
		return wfn(CGRectNull, kCGWindowListOptionIncludingWindow, (CGWindowID)targetID, kCGWindowImageBoundsIgnoreFraming | kCGWindowImageNominalResolution);
	}
	static nodunoCGDisplayCreateImageFn dfn = NULL;
	if (!dfn) dfn = (nodunoCGDisplayCreateImageFn)dlsym(h, "CGDisplayCreateImage");
	if (!dfn) return NULL;
	CGDirectDisplayID did = targetID ? (CGDirectDisplayID)targetID : CGMainDisplayID();
	return dfn(did);
}

static int nodunoCaptureAdminSourceJPEG(int isWindow, uint32_t targetID, int qualityPct, int maxWidth, void **outPtr, int *outLen) {
	CGImageRef img = nodunoCaptureDarwinSource(isWindow, targetID, maxWidth);
	if (!img) return -1;

	size_t w = CGImageGetWidth(img);
	size_t h = CGImageGetHeight(img);
	CGImageRef finalImg = img;
	if (maxWidth > 0 && (int)w > maxWidth) {
		size_t nw = (size_t)maxWidth;
		size_t nh = (h * nw) / w;
		if (nh < 1) nh = 1;
		CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
		CGContextRef ctx = CGBitmapContextCreate(NULL, nw, nh, 8, nw * 4, cs, kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
		CGColorSpaceRelease(cs);
		if (ctx) {
			CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
			CGContextDrawImage(ctx, CGRectMake(0, 0, nw, nh), img);
			CGImageRef scaled = CGBitmapContextCreateImage(ctx);
			CGContextRelease(ctx);
			if (scaled) {
				finalImg = scaled;
				CGImageRelease(img);
			}
		}
	}

	CFMutableDataRef data = CFDataCreateMutable(kCFAllocatorDefault, 0);
	CGImageDestinationRef dest = CGImageDestinationCreateWithData(data, CFSTR("public.jpeg"), 1, NULL);
	if (!dest) {
		CFRelease(data);
		CGImageRelease(finalImg);
		return -2;
	}
	double q = (double)qualityPct / 100.0;
	if (q < 0.1) q = 0.1;
	if (q > 1.0) q = 1.0;
	CFNumberRef qNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberDoubleType, &q);
	const void *keys[1] = { kCGImageDestinationLossyCompressionQuality };
	const void *vals[1] = { qNum };
	CFDictionaryRef opts = CFDictionaryCreate(kCFAllocatorDefault, keys, vals, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CGImageDestinationAddImage(dest, finalImg, opts);
	bool ok = CGImageDestinationFinalize(dest);
	CFRelease(opts);
	CFRelease(qNum);
	CFRelease(dest);
	CGImageRelease(finalImg);
	if (!ok) {
		CFRelease(data);
		return -3;
	}
	CFIndex len = CFDataGetLength(data);
	void *buf = malloc((size_t)len);
	if (!buf) {
		CFRelease(data);
		return -4;
	}
	CFDataGetBytes(data, CFRangeMake(0, len), (UInt8 *)buf);
	CFRelease(data);
	*outPtr = buf;
	*outLen = (int)len;
	return 0;
}

static char *nodunoListDarwinCastSources(void) {
	CFMutableStringRef acc = CFStringCreateMutable(kCFAllocatorDefault, 0);
	CGDirectDisplayID disps[8];
	uint32_t dCount = 0;
	if (CGGetActiveDisplayList(8, disps, &dCount) == kCGErrorSuccess) {
		CGDirectDisplayID mainID = CGMainDisplayID();
		for (uint32_t i = 0; i < dCount; i++) {
			size_t dw = CGDisplayPixelsWide(disps[i]);
			size_t dh = CGDisplayPixelsHigh(disps[i]);
			const char *tag = (disps[i] == mainID) ? " (Primary)" : "";
			CFStringAppendFormat(acc, NULL, CFSTR("display:%u\tDisplay %u%s (%zux%zu)\n"), (unsigned)disps[i], i + 1, tag, dw, dh);
		}
	}
	CFArrayRef wins = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (wins) {
		CFIndex n = CFArrayGetCount(wins);
		int added = 0;
		for (CFIndex i = 0; i < n && added < 40; i++) {
			CFDictionaryRef d = (CFDictionaryRef)CFArrayGetValueAtIndex(wins, i);
			CFNumberRef numRef = (CFNumberRef)CFDictionaryGetValue(d, kCGWindowNumber);
			CFNumberRef layerRef = (CFNumberRef)CFDictionaryGetValue(d, kCGWindowLayer);
			CFStringRef ownerRef = (CFStringRef)CFDictionaryGetValue(d, kCGWindowOwnerName);
			CFStringRef nameRef = (CFStringRef)CFDictionaryGetValue(d, kCGWindowName);
			int layer = 0;
			uint32_t wid = 0;
			if (layerRef) CFNumberGetValue(layerRef, kCFNumberIntType, &layer);
			if (numRef) CFNumberGetValue(numRef, kCFNumberSInt32Type, &wid);
			if (layer != 0 || wid == 0 || !ownerRef) continue;
			if (nameRef && CFStringGetLength(nameRef) > 0) {
				CFStringAppendFormat(acc, NULL, CFSTR("window:%u\tWindow: %@ — %@\n"), (unsigned)wid, ownerRef, nameRef);
			} else {
				CFStringAppendFormat(acc, NULL, CFSTR("window:%u\tApp: %@\n"), (unsigned)wid, ownerRef);
			}
			added++;
		}
		CFRelease(wins);
	}
	CFIndex maxLen = CFStringGetMaximumSizeForEncoding(CFStringGetLength(acc), kCFStringEncodingUTF8) + 1;
	char *out = (char *)malloc((size_t)maxLen);
	if (out) {
		if (!CFStringGetCString(acc, out, maxLen, kCFStringEncodingUTF8)) {
			out[0] = 0;
		}
	}
	CFRelease(acc);
	return out;
}
*/
import "C"

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"unsafe"
)

func hasLocalScreenCapturePermission() bool {
	return C.nodunoHasScreenPerm() != 0
}

func requestLocalScreenCapturePermission() bool {
	return C.nodunoRequestScreenPerm() != 0
}

func openLocalScreenRecordingSettings() {
	_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture").Start()
}

func resetLocalScreenRecordingPermission() {
	_ = exec.Command("tccutil", "reset", "ScreenCapture", "io.noduno.admin").Run()
	openLocalScreenRecordingSettings()
}

func listLocalCastSources() []castSource {
	C.nodunoInvalidateSCKCache()
	cStr := C.nodunoListDarwinCastSources()
	if cStr == nil {
		return []castSource{{ID: "display:0", Label: "Primary Display"}}
	}
	defer C.free(unsafe.Pointer(cStr))
	raw := C.GoString(cStr)
	var out []castSource
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if parts := strings.SplitN(line, "\t", 2); len(parts) == 2 && parts[0] != "" {
			out = append(out, castSource{ID: parts[0], Label: parts[1]})
		}
	}
	if len(out) == 0 {
		return []castSource{{ID: "display:0", Label: "Primary Display"}}
	}
	return out
}

func captureLocalSourceJPEG(sourceID string, quality int, maxWidth int) ([]byte, error) {
	if !hasLocalScreenCapturePermission() {
		return nil, fmt.Errorf("Screen Recording permission not granted for this build; click Reset & Open Settings in Screen Cast")
	}
	isWin := 0
	var target uint32
	if strings.HasPrefix(sourceID, "window:") {
		isWin = 1
		v, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "window:"), 10, 32)
		target = uint32(v)
	} else if strings.HasPrefix(sourceID, "display:") {
		v, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "display:"), 10, 32)
		target = uint32(v)
	}
	var ptr unsafe.Pointer
	var length C.int
	rc := C.nodunoCaptureAdminSourceJPEG(C.int(isWin), C.uint32_t(target), C.int(quality), C.int(maxWidth), &ptr, &length)
	if rc != 0 || ptr == nil || length <= 0 {
		return nil, fmt.Errorf("macOS screen capture failed (%d); grant Screen Recording in System Settings for Noduno Admin.app", int(rc))
	}
	defer C.free(ptr)
	out := make([]byte, int(length))
	copy(out, unsafe.Slice((*byte)(ptr), int(length)))
	return out, nil
}
