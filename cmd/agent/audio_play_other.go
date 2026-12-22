//go:build (!darwin || !cgo) && !windows && !linux

package main

import "fmt"

type agentAudioPlayer struct{}

func newAgentAudioPlayer(_ string, _ int) (*agentAudioPlayer, error) {
	return nil, fmt.Errorf("two-way audio playback is not supported on this platform")
}

func (p *agentAudioPlayer) Write(_ []byte) {}
func (p *agentAudioPlayer) Close()         {}
