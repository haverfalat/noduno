//go:build darwin && cgo

package media

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreGraphics

#import <CoreGraphics/CoreGraphics.h>

static int nodunoHasScreenPerm(void) {
	return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

static int nodunoRequestScreenPerm(void) {
	return CGRequestScreenCaptureAccess() ? 1 : 0;
}
*/
import "C"

import "os/exec"

func HasLocalScreenCapturePermission() bool {
	return C.nodunoHasScreenPerm() != 0
}

func RequestLocalScreenCapturePermission() bool {
	return C.nodunoRequestScreenPerm() != 0
}

func OpenLocalScreenRecordingSettings() {
	_ = exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture").Start()
}

func ResetLocalScreenRecordingPermission() {
	_ = exec.Command("tccutil", "reset", "ScreenCapture", "io.noduno.admin").Run()
	OpenLocalScreenRecordingSettings()
}
