//go:build darwin && !cgo

package media

import "errors"

func HasLocalScreenCapturePermission() bool     { return false }
func RequestLocalScreenCapturePermission() bool { return false }
func OpenLocalScreenRecordingSettings()         {}
func ResetLocalScreenRecordingPermission()      {}

func ListLocalCastSources() []CastSource { return nil }

func CaptureLocalSourceJPEG(_ string, _ int, _ int) ([]byte, error) {
	return nil, errors.New("macOS screen capture requires a CGO-enabled Noduno build")
}
