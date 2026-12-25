//go:build (!windows && !darwin && !linux) || (darwin && !cgo)

package lock

import (
	"fmt"

	"noduno/pkg/protocol"
)

func RunDarwinViewer() {}

func StartViewer(protocol.DemoConfig) error {
	return fmt.Errorf("demo viewer is not supported on this platform")
}

func PushFrame([]byte) error {
	return nil
}

func StopViewer() error {
	return nil
}
