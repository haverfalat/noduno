package audio

import (
	mediaaudio "noduno/pkg/media/audio"
)

type agentAudioPlayer struct {
	p *mediaaudio.Player
}

func newAgentAudioPlayer(_ string, sampleRate int) (*agentAudioPlayer, error) {
	p, err := mediaaudio.NewPlayer(sampleRate, 1)
	if err != nil {
		return nil, err
	}
	return &agentAudioPlayer{p: p}, nil
}

func (p *agentAudioPlayer) Write(pcm []byte) {
	if p != nil && p.p != nil {
		p.p.Write(pcm)
	}
}

func (p *agentAudioPlayer) Close() {
	if p != nil && p.p != nil {
		_ = p.p.Close()
	}
}
