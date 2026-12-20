package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var waveOut = windows.NewLazySystemDLL("winmm.dll")

var (
	openWaveOut      = waveOut.NewProc("waveOutOpen")
	closeWaveOut     = waveOut.NewProc("waveOutClose")
	prepareWaveOut   = waveOut.NewProc("waveOutPrepareHeader")
	unprepareWaveOut = waveOut.NewProc("waveOutUnprepareHeader")
	writeWaveOut     = waveOut.NewProc("waveOutWrite")
	resetWaveOut     = waveOut.NewProc("waveOutReset")
)

type waveOutFormat struct {
	tag, channels                   uint16
	sampleRate, bytesPerSecond      uint32
	blockAlign, bitsPerSample, size uint16
}

type waveOutHeader struct {
	data             uintptr
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}

type audioPlayer struct {
	mu     sync.Mutex
	handle uintptr
}

func newAudioPlayer(rate int) *audioPlayer {
	format := waveOutFormat{tag: 1, channels: 1, sampleRate: uint32(rate), bytesPerSecond: uint32(rate * 2), blockAlign: 2, bitsPerSample: 16}
	var handle uintptr
	if result, _, _ := openWaveOut.Call(uintptr(unsafe.Pointer(&handle)), ^uintptr(0), uintptr(unsafe.Pointer(&format)), 0, 0, 0); result != 0 {
		return nil
	}
	return &audioPlayer{handle: handle}
}

func (p *audioPlayer) Write(pcm []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle == 0 || len(pcm) == 0 {
		return
	}
	var pins runtime.Pinner
	pins.Pin(&pcm[0])
	header := &waveOutHeader{data: uintptr(unsafe.Pointer(&pcm[0])), length: uint32(len(pcm))}
	pins.Pin(header)
	defer pins.Unpin()
	ptr, size := uintptr(unsafe.Pointer(header)), unsafe.Sizeof(*header)
	if result, _, _ := prepareWaveOut.Call(p.handle, ptr, size); result != 0 {
		return
	}
	defer unprepareWaveOut.Call(p.handle, ptr, size)
	if result, _, _ := writeWaveOut.Call(p.handle, ptr, size); result != 0 {
		return
	}
	deadline := time.Now().Add(time.Second)
	for atomic.LoadUint32(&header.flags)&1 == 0 {
		if time.Now().After(deadline) {
			resetWaveOut.Call(p.handle)
			return
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (p *audioPlayer) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handle != 0 {
		resetWaveOut.Call(p.handle)
		closeWaveOut.Call(p.handle)
		p.handle = 0
	}
}
