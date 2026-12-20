//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AVFoundation -framework CoreGraphics -framework ApplicationServices -framework CoreFoundation -framework Foundation
#import <AVFoundation/AVFoundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Foundation/Foundation.h>

static int nodunoRequestMedia(AVMediaType t) {
	@autoreleasepool {
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:t];
		if (st == AVAuthorizationStatusAuthorized) return 1;
		if (st == AVAuthorizationStatusNotDetermined) {
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			__block BOOL granted = NO;
			[AVCaptureDevice requestAccessForMediaType:t completionHandler:^(BOOL ok) {
				granted = ok;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC));
			return granted ? 1 : 0;
		}
		return 0;
	}
}

static int nodunoRequestAllPermissions(int *cam, int *mic, int *screen, int *ax) {
	*cam = nodunoRequestMedia(AVMediaTypeVideo);
	*mic = nodunoRequestMedia(AVMediaTypeAudio);
	*screen = CGRequestScreenCaptureAccess() ? 1 : 0;
	const void *keys[] = { kAXTrustedCheckOptionPrompt };
	const void *vals[] = { kCFBooleanTrue };
	CFDictionaryRef opts = CFDictionaryCreate(kCFAllocatorDefault, keys, vals, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	*ax = AXIsProcessTrustedWithOptions(opts) ? 1 : 0;
	if (opts) CFRelease(opts);
	return 1;
}
*/
import "C"
import "log"

func requestPlatformPermissions() {
	var cam, mic, screen, ax C.int
	log.Print("Requesting macOS permissions (Camera, Microphone, Screen Recording, Accessibility)…")
	C.nodunoRequestAllPermissions(&cam, &mic, &screen, &ax)
	log.Printf("macOS permissions status: camera=%v microphone=%v screen=%v accessibility=%v",
		cam != 0, mic != 0, screen != 0, ax != 0)
}
