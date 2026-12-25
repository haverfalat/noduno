package audio

import (
	"io"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

var (
	otoMu  sync.Mutex
	otoCtx *oto.Context
)

func getOtoContext() (*oto.Context, error) {
	otoMu.Lock()
	defer otoMu.Unlock()
	if otoCtx != nil {
		return otoCtx, nil
	}
	op := &oto.NewContextOptions{
		SampleRate:   playbackRate,
		ChannelCount: playbackChannels,
		Format:       oto.FormatSignedInt16LE,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return nil, err
	}
	<-ready
	otoCtx = ctx
	return ctx, nil
}

type Player struct {
	mu     sync.Mutex
	buf    *pcmRing
	player *oto.Player
	pcm    *PlaybackPCM16
	closed bool
}

func NewPlayer(sampleRate, channels int) (*Player, error) {
	pcm, err := NewPlaybackPCM16(sampleRate, channels)
	if err != nil {
		return nil, err
	}
	ctx, err := getOtoContext()
	if err != nil {
		return nil, err
	}

	capBytes := (playbackRate * playbackChannels * 2 * 600) / 1000
	prefill := (playbackRate * playbackChannels * 2 * 60) / 1000
	ring := newPCMRing(capBytes, prefill)
	p := ctx.NewPlayer(ring)
	p.Play()
	return &Player{buf: ring, player: p, pcm: pcm}, nil
}

func (p *Player) Write(pcm []byte) {
	if p == nil || len(pcm) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.buf.Push(p.pcm.Convert(pcm))
	}
}

func (p *Player) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	p.buf.Close()
	if p.player != nil {
		return p.player.Close()
	}
	return nil
}

type pcmRing struct {
	mu      sync.Mutex
	data    []byte
	r, w, n int
	prefill int
	priming bool
	closed  bool
}

func newPCMRing(capacity, prefill int) *pcmRing {
	if capacity < 4096 {
		capacity = 4096
	}
	return &pcmRing{
		data:    make([]byte, capacity),
		prefill: prefill,
		priming: true,
	}
}

func (b *pcmRing) Push(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(p) == 0 {
		return
	}

	if len(p) >= len(b.data) {
		p = p[len(p)-len(b.data):]
		copy(b.data, p)
		b.r, b.w, b.n = 0, 0, len(b.data)
		b.priming = false
		return
	}
	if free := len(b.data) - b.n; len(p) > free {
		drop := len(p) - free
		b.r = (b.r + drop) % len(b.data)
		b.n -= drop
	}
	first := min(len(b.data)-b.w, len(p))
	copy(b.data[b.w:b.w+first], p[:first])
	if len(p) > first {
		copy(b.data[:len(p)-first], p[first:])
	}
	b.w = (b.w + len(p)) % len(b.data)
	b.n += len(p)
}

func (b *pcmRing) Read(dst []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, io.EOF
	}
	if b.priming && b.n >= b.prefill {
		b.priming = false
	}
	if b.priming || b.n == 0 {
		clear(dst)

		b.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		b.mu.Lock()
		if b.closed {
			return 0, io.EOF
		}
		return len(dst), nil
	}
	got := min(b.n, len(dst))
	first := min(len(b.data)-b.r, got)
	copy(dst[:first], b.data[b.r:b.r+first])
	if got > first {
		copy(dst[first:got], b.data[:got-first])
	}
	b.r = (b.r + got) % len(b.data)
	b.n -= got
	if got < len(dst) {
		clear(dst[got:])
	}
	return len(dst), nil
}

func (b *pcmRing) Close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}
