//go:build (darwin && !cgo) || (!darwin && !linux && !windows && !js)

package main

type audioPlayer struct{}

func newAudioPlayer(int) *audioPlayer { return &audioPlayer{} }
func (p *audioPlayer) Write([]byte)   {}
func (p *audioPlayer) Close()         {}
