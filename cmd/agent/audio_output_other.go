//go:build !linux && !windows && (!darwin || !cgo)

package main

import "errors"

func captureOutputPCM(string, int, int, <-chan struct{}, func([]byte) bool) error {
	return errors.New("playback capture is unavailable on this device")
}
