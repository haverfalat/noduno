//go:build darwin && cgo

package activity

/*
#cgo LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>
static double macIdleSeconds(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType);
}
*/
import "C"
import "time"

func idleDuration() time.Duration {
	sec := float64(C.macIdleSeconds())
	if sec < 0 {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}
