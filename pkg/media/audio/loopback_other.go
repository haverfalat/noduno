//go:build !darwin || !cgo

package audio

import "fmt"

func MacPlaybackAvailable() bool { return false }

func CaptureMacPlayback(string, int, int, <-chan struct{}, func([]byte) bool) error {
	return fmt.Errorf("macOS playback capture is unavailable on this platform")
}
