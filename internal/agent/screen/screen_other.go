//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package screen

import (
	"fmt"
	"image"
	"noduno/pkg/protocol"
)

func platformIsHeadless() bool         { return true }
func screenInputTrusted() bool         { return false }
func ListDisplays() []protocol.Display { return nil }
func CaptureDisplay(int, float64) (image.Image, error) {
	return nil, fmt.Errorf("screen capture unsupported on this platform")
}
func screenMouse(int, string, float64, float64, string)    {}
func screenScroll(int, float64, float64, float64, float64) {}
func screenKey(string, string, string, []string)           {}
func ReadClipboardText() (string, error)                   { return "", fmt.Errorf("clipboard unavailable") }
func GetClipboardText() string                             { return "" }
func SetClipboardText(string) error                        { return fmt.Errorf("clipboard unavailable") }
