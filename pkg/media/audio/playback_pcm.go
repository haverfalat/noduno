package audio

import (
	"encoding/binary"
	"errors"
	"slices"
)

const (
	playbackRate     = 48000
	playbackChannels = 2
)

type PlaybackPCM16 struct {
	rate       int64
	frameBytes int
	left       int64
	right      int64
	phase      int64
	started    bool
	output     []byte
}

func NewPlaybackPCM16(rate, channels int) (*PlaybackPCM16, error) {
	if rate <= 0 {
		rate = 24000
	}
	if channels <= 0 {
		channels = 1
	}
	if rate < 8000 || rate > 192000 || channels > 2 {
		return nil, errors.New("PCM playback requires mono or stereo at 8-192 kHz")
	}
	return &PlaybackPCM16{rate: int64(rate), frameBytes: channels * 2}, nil
}

func (c *PlaybackPCM16) Convert(pcm []byte) []byte {
	frames := len(pcm) / c.frameBytes
	if c.rate == playbackRate && c.frameBytes == playbackChannels*2 {
		return pcm[:frames*c.frameBytes]
	}
	if frames == 0 {
		return nil
	}
	estimatedFrames := int(int64(frames)*playbackRate/c.rate) + 1
	out := slices.Grow(c.output[:0], estimatedFrames*playbackChannels*2)
	for i := 0; i < frames; i++ {
		frame := pcm[i*c.frameBytes:]
		left := int64(int16(binary.LittleEndian.Uint16(frame)))
		right := left
		if c.frameBytes == 4 {
			right = int64(int16(binary.LittleEndian.Uint16(frame[2:])))
		}
		if !c.started {
			out = binary.LittleEndian.AppendUint16(out, uint16(left))
			out = binary.LittleEndian.AppendUint16(out, uint16(right))
			c.started = true
			c.phase = c.rate
		} else {
			for c.phase <= playbackRate {
				l := c.left + (left-c.left)*c.phase/playbackRate
				r := c.right + (right-c.right)*c.phase/playbackRate
				out = binary.LittleEndian.AppendUint16(out, uint16(l))
				out = binary.LittleEndian.AppendUint16(out, uint16(r))
				c.phase += c.rate
			}
			c.phase -= playbackRate
		}
		c.left, c.right = left, right
	}
	c.output = out
	return out
}
