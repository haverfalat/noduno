//go:build (darwin && !cgo) || (!darwin && !linux && !windows)

package audio

import "noduno/pkg/protocol"

func State(bool) protocol.AudioState {
	return protocol.AudioState{Message: "Audio is unavailable in this agent build."}
}
func Set(protocol.AudioSetting) bool { return false }
