package transport

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

type Backoff struct {
	Base    time.Duration
	Max     time.Duration
	attempt int
}

func NewBackoff(base, max time.Duration) *Backoff {
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	if max < base {
		max = 30 * time.Second
	}
	return &Backoff{Base: base, Max: max}
}

func (b *Backoff) Next() time.Duration {
	shift := b.attempt
	if shift > 10 {
		shift = 10
	}
	b.attempt++
	ceiling := b.Base << shift
	if ceiling > b.Max || ceiling <= 0 {
		ceiling = b.Max
	}

	half := ceiling / 2
	if half <= 0 {
		return ceiling
	}
	var r [8]byte
	_, _ = rand.Read(r[:])
	jitter := time.Duration(binary.LittleEndian.Uint64(r[:]) % uint64(half+1))
	return half + jitter
}

func (b *Backoff) Reset() {
	b.attempt = 0
}
