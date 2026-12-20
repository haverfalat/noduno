//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package main

import (
	"fmt"
	"image"
	"noduno/internal/protocol"
)

func screenInputTrusted() bool         { return false }
func listDisplays() []protocol.Display { return nil }
func captureDisplay(int, float64) (image.Image, error) {
	return nil, fmt.Errorf("screen capture unsupported on this platform")
}
func screenMouse(int, string, float64, float64, string)    {}
func screenScroll(int, float64, float64, float64, float64) {}
func screenKey(string, string, string, []string)           {}
func getClipboardText() string                             { return "" }
func setClipboardText(string) error                        { return fmt.Errorf("clipboard unavailable") }
