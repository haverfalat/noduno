package transport

import (
	"crypto/rand"
	"encoding/binary"
	"time"
)

// Backoff computes adaptive exponential backoff durations with cryptographic jitter
// to prevent reconnect storms after transient network outages.
type Backoff struct {
	Base    time.Duration
	Max     time.Duration
	attempt int
}

// NewBackoff creates a Backoff with sensible defaults (500ms base, 30s max).
func NewBackoff(base, max time.Duration) *Backoff {
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	if max < base {
		max = 30 * time.Second
	}
	return &Backoff{Base: base, Max: max}
}

// Next returns the next jittered delay and increments the attempt counter.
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
	// Equal jitter: [ceiling/2, ceiling] using crypto/rand.
	half := ceiling / 2
	if half <= 0 {
		return ceiling
	}
	var r [8]byte
	_, _ = rand.Read(r[:])
	jitter := time.Duration(binary.LittleEndian.Uint64(r[:]) % uint64(half+1))
	return half + jitter
}

// Reset clears the attempt counter after a healthy connection is established.
func (b *Backoff) Reset() {
	b.attempt = 0
}
