//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package audio

import "fmt"

func captureAudioPCM(string, int, int, <-chan struct{}, func([]byte) bool) error {
	return fmt.Errorf("audio streaming unsupported on this platform")
}
