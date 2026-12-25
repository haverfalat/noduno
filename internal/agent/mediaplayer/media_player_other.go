//go:build (!windows && !darwin && !linux) || (darwin && !cgo)

package mediaplayer

import (
	"fmt"

	"noduno/pkg/protocol"
)

func RunHost(_ string) {}

func startPlatformMediaPlayer(_ protocol.MediaPlayRequest) (mediaBackend, error) {
	return nil, fmt.Errorf("managed media player is not supported on this platform")
}
