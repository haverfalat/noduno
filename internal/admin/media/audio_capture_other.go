//go:build (!darwin || !cgo) && !windows && !linux

package media

import "fmt"

func ListLocalMics() []LocalMicDevice {
	return nil
}

func CaptureLocalMic(_ string, _, _ int, _ <-chan struct{}, _ func([]byte) bool) error {
	return fmt.Errorf("local microphone talkback is available in the native desktop console")
}
