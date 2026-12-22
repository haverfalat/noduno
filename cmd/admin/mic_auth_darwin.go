//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AVFoundation -framework Foundation
#import <AVFoundation/AVFoundation.h>
#import <Foundation/Foundation.h>
#include <stdio.h>

static int nodunoAdminRequestMicAuth(char *errBuf, int errCap) {
	@autoreleasepool {
		AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		if (st == AVAuthorizationStatusAuthorized) {
			return 1;
		}
		if (st == AVAuthorizationStatusNotDetermined) {
			id desc = [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"];
			if (!desc) {
				snprintf(errBuf, errCap, "macOS Microphone permission cannot be requested because this binary has no NSMicrophoneUsageDescription in Info.plist. Run Noduno Admin.app or update to v1.0.11+.");
				return 0;
			}
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			__block BOOL granted = NO;
			[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL ok) {
				granted = ok;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC));
			dispatch_release(sem);
			if (granted) {
				return 1;
			}
			st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
		}
		if (st == AVAuthorizationStatusRestricted) {
			snprintf(errBuf, errCap, "Microphone access is restricted by macOS policy.");
		} else {
			snprintf(errBuf, errCap, "Microphone permission denied. Enable Noduno Admin in System Settings > Privacy & Security > Microphone.");
		}
		return 0;
	}
}
*/
import "C"

import "fmt"

func requestLocalMicPermission() error {
	ensureInstalledMacPlist()
	var errBuf [512]C.char
	if C.nodunoAdminRequestMicAuth(&errBuf[0], 512) == 0 {
		return fmt.Errorf("%s", C.GoString(&errBuf[0]))
	}
	return nil
}
