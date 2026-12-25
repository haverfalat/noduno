//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package camera

import (
	"fmt"

	"noduno/pkg/protocol"
)

func notifyCameraActive(string, bool) {}

func List() []protocol.CameraDevice { return nil }

func streamCamera(_ string, _, _, _ int, _ func() int, _ <-chan struct{}, _ func(w, h int, data []byte, isJPEG bool) bool) error {
	return fmt.Errorf("camera streaming requires CGO on macOS or a supported OS")
}
