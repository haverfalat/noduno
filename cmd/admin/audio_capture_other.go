//go:build (!darwin || !cgo) && !windows && !linux

package main

import "fmt"

type localMicDevice struct {
	ID      string
	Name    string
	Kind    string
	Default bool
}

func listLocalMics() []localMicDevice {
	return nil
}

func captureLocalMic(_ string, _, _ int, _ <-chan struct{}, _ func([]byte) bool) error {
	return fmt.Errorf("local microphone talkback is available in the native desktop console")
}
