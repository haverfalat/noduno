package tests

import (
	"bytes"
	"encoding/binary"
	"testing"

	"noduno/pkg/media/audio"
)

func TestPlaybackPCM16KeepsTimingAcrossPackets(t *testing.T) {
	pcm := func(values ...int16) []byte {
		var data []byte
		for _, v := range values {
			data = binary.LittleEndian.AppendUint16(data, uint16(v))
		}
		return data
	}
	converter, err := audio.NewPlaybackPCM16(24000, 1)
	if err != nil {
		t.Fatal(err)
	}
	first := converter.Convert(pcm(0, 1000))
	if !bytes.Equal(first, pcm(0, 0, 500, 500, 1000, 1000)) {
		t.Fatalf("first packet has incorrect samples: %v", first)
	}
	second := converter.Convert(pcm(2000))
	if !bytes.Equal(second, pcm(1500, 1500, 2000, 2000)) {
		t.Fatalf("interpolation did not continue across packets: %v", second)
	}

	stereo, err := audio.NewPlaybackPCM16(48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	in := pcm(-100, 100, -200, 200)
	if out := stereo.Convert(in); !bytes.Equal(out, in) {
		t.Fatalf("native format changed: %v", out)
	}
}
