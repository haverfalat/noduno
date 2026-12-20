//go:build !windows && !darwin && !linux

package main

import (
	"fmt"

	"noduno/internal/protocol"
)

func runDarwinDemoViewer() {}

func startDemoViewer(protocol.DemoConfig) error {
	return fmt.Errorf("demo viewer is not supported on this platform")
}

func pushDemoFrame([]byte) error {
	return nil
}

func stopDemoViewer() error {
	return nil
}
