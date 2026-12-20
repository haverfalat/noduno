package main

import (
	"encoding/binary"
	"sync"
	"syscall/js"
	"unsafe"
)

var browserAudio struct {
	sync.Mutex
	context js.Value
}

// Resume from the operator's click so the browser can grant playback.
func enableAudioPlayback() {
	browserAudio.Lock()
	defer browserAudio.Unlock()
	if browserAudio.context.IsUndefined() {
		constructor := js.Global().Get("AudioContext")
		if constructor.Type() != js.TypeFunction {
			return
		}
		browserAudio.context = constructor.New()
	}
	browserAudio.context.Call("resume")
}

type audioPlayer struct {
	mu              sync.Mutex
	context, output js.Value
	sampleRate      int
	next            float64
	closed          bool
}

func newAudioPlayer(sampleRate int) *audioPlayer {
	browserAudio.Lock()
	context := browserAudio.context
	browserAudio.Unlock()
	if context.IsUndefined() {
		return nil
	}
	output := context.Call("createGain")
	output.Call("connect", context.Get("destination"))
	return &audioPlayer{context: context, output: output, sampleRate: sampleRate}
}

func (p *audioPlayer) Write(pcm []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := len(pcm) / 2
	if p.closed || count == 0 || p.context.Get("state").String() != "running" {
		return
	}
	now := p.context.Get("currentTime").Float()
	if p.next > now+.25 {
		return
	}
	samples := make([]float32, count)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	buffer := p.context.Call("createBuffer", 1, count, p.sampleRate)
	channel := buffer.Call("getChannelData", 0)
	dest := js.Global().Get("Uint8Array").New(channel.Get("buffer"), channel.Get("byteOffset"), 4*count)
	js.CopyBytesToJS(dest, unsafe.Slice((*byte)(unsafe.Pointer(&samples[0])), 4*count))
	node := p.context.Call("createBufferSource")
	node.Set("buffer", buffer)
	node.Call("connect", p.output)
	if p.next < now {
		p.next = now + .025
	}
	node.Call("start", p.next)
	p.next += buffer.Get("duration").Float()
}

func (p *audioPlayer) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		p.output.Call("disconnect")
	}
}
