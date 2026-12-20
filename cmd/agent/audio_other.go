//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package main

import "noduno/internal/protocol"

func audioState(bool) protocol.AudioState {
	return protocol.AudioState{Message: "Audio is unavailable in this agent build."}
}
func setAudio(protocol.AudioSetting) bool { return false }
