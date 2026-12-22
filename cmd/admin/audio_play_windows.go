//go:build windows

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

const winPlayBufCount = 6

type audioPlayer struct {
	mu           sync.Mutex
	handle       uintptr
	ring         []byte
	ringRead     int
	ringWrite    int
	ringCount    int
	prefillBytes int
	priming      bool
	lastSample   int16
	stopCh       chan struct{}
	doneCh       chan struct{}
	closed       bool
}

func newAudioPlayer(rate int) *audioPlayer {
	if rate <= 0 {
		rate = 24000
	}
	format := waveOutFormat{
		tag:            1,
		channels:       1,
		sampleRate:     uint32(rate),
		bytesPerSecond: uint32(rate * 2),
		blockAlign:     2,
		bitsPerSample:  16,
	}
	var handle uintptr
	if result, _, _ := openWaveOut.Call(uintptr(unsafe.Pointer(&handle)), ^uintptr(0), uintptr(unsafe.Pointer(&format)), 0, 0, 0); result != 0 {
		return nil
	}
	bufBytes := ((rate * 2 * 25) / 1000) &^ 1
	if bufBytes < 800 {
		bufBytes = 800
	}
	ringCap := ((rate * 2 * 600) / 1000) &^ 1
	if ringCap < bufBytes*16 {
		ringCap = bufBytes * 16
	}
	prefill := ((rate * 2 * 80) / 1000) &^ 1
	p := &audioPlayer{
		handle:       handle,
		ring:         make([]byte, ringCap),
		prefillBytes: prefill,
		priming:      true,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
	go p.pump(bufBytes)
	return p
}

func (p *audioPlayer) pull(dst []byte) {
	want := len(dst)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.priming && p.ringCount >= p.prefillBytes {
		p.priming = false
	}
	got := 0
	if !p.priming && p.ringCount > 0 {
		got = min(p.ringCount, want)
		first := min(len(p.ring)-p.ringRead, got)
		copy(dst[:first], p.ring[p.ringRead:p.ringRead+first])
		if got > first {
			copy(dst[first:got], p.ring[:got-first])
		}
		p.ringRead = (p.ringRead + got) % len(p.ring)
		p.ringCount -= got
		if got >= 2 {
			p.lastSample = int16(uint16(dst[got-2]) | uint16(dst[got-1])<<8)
		}
	}
	if got < want {
		clear(dst[got:])
		remSamples := (want - got) / 2
		if remSamples > 32 {
			remSamples = 32
		}
		tail := int32(p.lastSample)
		for i := 0; i < remSamples; i++ {
			s := int16(tail * int32(remSamples-1-i) / int32(remSamples))
			u := uint16(s)
			dst[got+i*2] = byte(u)
			dst[got+i*2+1] = byte(u >> 8)
		}
		p.lastSample = 0
		if p.ringCount == 0 {
			p.priming = true
		}
	}
}

func (p *audioPlayer) pump(bufBytes int) {
	defer close(p.doneCh)
	const whdrDone = 0x00000001
	bufs := make([][]byte, winPlayBufCount)
	hdrs := make([]waveOutHeader, winPlayBufCount)
	var pins runtime.Pinner
	pins.Pin(&hdrs[0])
	prepared := 0
	for i := range hdrs {
		bufs[i] = make([]byte, bufBytes)
		pins.Pin(&bufs[i][0])
		hdrs[i] = waveOutHeader{data: uintptr(unsafe.Pointer(&bufs[i][0])), length: uint32(bufBytes)}
		if r, _, _ := prepareWaveOut.Call(p.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r != 0 {
			break
		}
		prepared++
		// Queue initial silence so hardware clock starts smoothly without gaps.
		writeWaveOut.Call(p.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}
	defer func() {
		resetWaveOut.Call(p.handle)
		for i := 0; i < prepared; i++ {
			unprepareWaveOut.Call(p.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		closeWaveOut.Call(p.handle)
		pins.Unpin()
	}()
	if prepared == 0 {
		return
	}

	idx := 0
	for {
		select {
		case <-p.stopCh:
			return
		default:
		}
		if atomic.LoadUint32(&hdrs[idx].flags)&whdrDone != 0 {
			p.pull(bufs[idx])
			atomic.StoreUint32(&hdrs[idx].flags, hdrs[idx].flags&^whdrDone)
			writeWaveOut.Call(p.handle, uintptr(unsafe.Pointer(&hdrs[idx])), unsafe.Sizeof(hdrs[idx]))
			idx = (idx + 1) % prepared
			continue
		}
		time.Sleep(4 * time.Millisecond)
	}
}

func (p *audioPlayer) Write(pcm []byte) {
	if p == nil || len(pcm) < 2 {
		return
	}
	n := len(pcm) &^ 1
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	capN := len(p.ring)
	maxBacklog := (capN * 6) / 10
	if p.ringCount+n > maxBacklog {
		drop := ((p.ringCount + n) - (p.prefillBytes * 2)) &^ 1
		if drop > p.ringCount {
			drop = p.ringCount &^ 1
		}
		if drop > 0 {
			p.ringRead = (p.ringRead + drop) % capN
			p.ringCount -= drop
		}
	}
	if n > capN {
		pcm = pcm[n-capN:]
		n = capN
	}
	free := capN - p.ringCount
	if n > free {
		drop := ((n - free) + 1) &^ 1
		p.ringRead = (p.ringRead + drop) % capN
		p.ringCount -= drop
	}
	first := min(capN-p.ringWrite, n)
	copy(p.ring[p.ringWrite:p.ringWrite+first], pcm[:first])
	if n > first {
		copy(p.ring[:n-first], pcm[first:n])
	}
	p.ringWrite = (p.ringWrite + n) % capN
	p.ringCount += n
}

func (p *audioPlayer) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.stopCh)
	p.mu.Unlock()
	<-p.doneCh
}
