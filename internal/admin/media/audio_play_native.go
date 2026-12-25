//go:build !js

package media

import (
	mediaaudio "noduno/pkg/media/audio"
)

type AudioPlayer struct {
	p *mediaaudio.Player
}

func NewAudioPlayer(rate int) *AudioPlayer {
	p, err := mediaaudio.NewPlayer(rate, 1)
	if err != nil {
		return nil
	}
	return &AudioPlayer{p: p}
}

func (p *AudioPlayer) Write(pcm []byte) {
	if p != nil && p.p != nil {
		p.p.Write(pcm)
	}
}

func (p *AudioPlayer) Close() {
	if p != nil && p.p != nil {
		_ = p.p.Close()
	}
}
