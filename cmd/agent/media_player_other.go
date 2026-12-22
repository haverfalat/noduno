//go:build !windows && !darwin && !linux

package main

import (
	"fmt"

	"noduno/internal/protocol"
)

func runMediaHost(_ string) {}

func startPlatformMediaPlayer(_ protocol.MediaPlayRequest) (mediaBackend, error) {
	return nil, fmt.Errorf("managed media player is not supported on this platform")
}
