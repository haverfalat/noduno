//go:build js

package media

import "fmt"

func HasLocalScreenCapturePermission() bool     { return true }
func RequestLocalScreenCapturePermission() bool { return true }
func OpenLocalScreenRecordingSettings()         {}
func ResetLocalScreenRecordingPermission()      {}

func ListLocalCastSources() []CastSource {
	return []CastSource{{ID: "display:0", Label: "Primary Display"}}
}

func CaptureLocalSourceJPEG(_ string, _ int, _ int) ([]byte, error) {
	return nil, fmt.Errorf("screen broadcasting from the browser requires the native Desktop Admin app")
}
