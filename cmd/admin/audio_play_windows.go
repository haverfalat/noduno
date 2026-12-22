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
	mu          sync.Mutex
	handle      uintptr
	ring        []int16
	ringRead    int
	ringWrite   int
	ringCount   int
	targetSamp  int
	lowSamp     int
	highSamp    int
	priming     bool
	emptyStreak int
	fracPos     float64
	curSample   int16
	nextSample  int16
	havePair    bool
	stopCh      chan struct{}
	doneCh      chan struct{}
	closed      bool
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
	bufSamp := (rate * 25) / 1000
	if bufSamp < 400 {
		bufSamp = 400
	}
	ringCap := max(rate, bufSamp*20)
	p := &audioPlayer{
		handle:     handle,
		ring:       make([]int16, ringCap),
		targetSamp: (rate * 100) / 1000,
		lowSamp:    (rate * 50) / 1000,
		highSamp:   (rate * 180) / 1000,
		priming:    true,
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
	}
	go p.pump(bufSamp * 2)
	return p
}

func (p *audioPlayer) popLocked() int16 {
	if p.ringCount <= 0 {
		return 0
	}
	s := p.ring[p.ringRead]
	p.ringRead = (p.ringRead + 1) % len(p.ring)
	p.ringCount--
	return s
}

func (p *audioPlayer) pull(dst []byte) {
	wantSamp := len(dst) / 2
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.priming && p.ringCount >= p.targetSamp {
		p.priming = false
		p.emptyStreak = 0
	}
	if p.priming || p.ringCount == 0 {
		clear(dst)
		fade := min(wantSamp, 32)
		tail := int32(p.curSample)
		for i := 0; i < fade; i++ {
			u := uint16(int16(tail * int32(fade-1-i) / int32(fade)))
			dst[i*2] = byte(u)
			dst[i*2+1] = byte(u >> 8)
		}
		p.curSample = 0
		p.nextSample = 0
		p.havePair = false
		p.emptyStreak++
		if p.emptyStreak >= 3 {
			p.priming = true
		}
		return
	}

	p.emptyStreak = 0
	step := 1.0
	if p.ringCount > p.highSamp {
		excess := min(4.0, float64(p.ringCount-p.targetSamp)/float64(p.targetSamp))
		step = 1.0 + 0.002*excess
	} else if p.ringCount < p.lowSamp {
		deficit := min(1.0, float64(p.targetSamp-p.ringCount)/float64(p.targetSamp))
		step = 1.0 - 0.003*deficit
	}

	if !p.havePair && p.ringCount >= 2 {
		p.curSample = p.popLocked()
		p.nextSample = p.popLocked()
		p.fracPos = 0
		p.havePair = true
	}

	produced := 0
	for produced < wantSamp && p.havePair {
		v := float64(p.curSample) + (float64(p.nextSample)-float64(p.curSample))*p.fracPos
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		u := uint16(int16(v))
		dst[produced*2] = byte(u)
		dst[produced*2+1] = byte(u >> 8)
		produced++
		p.fracPos += step
		for p.fracPos >= 1.0 {
			p.fracPos -= 1.0
			p.curSample = p.nextSample
			if p.ringCount > 0 {
				p.nextSample = p.popLocked()
			} else {
				p.havePair = false
				break
			}
		}
	}
	if produced < wantSamp {
		clear(dst[produced*2:])
		rem := wantSamp - produced
		fade := min(rem, 32)
		tail := int32(p.curSample)
		for i := 0; i < fade; i++ {
			u := uint16(int16(tail * int32(fade-1-i) / int32(fade)))
			dst[(produced+i)*2] = byte(u)
			dst[(produced+i)*2+1] = byte(u >> 8)
		}
		p.curSample = 0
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
	nSamp := len(pcm) / 2
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	capN := len(p.ring)
	emergencyCap := (capN * 7) / 10
	if p.ringCount+nSamp > emergencyCap {
		drop := (p.ringCount + nSamp) - p.targetSamp
		if drop > p.ringCount {
			drop = p.ringCount
		}
		if drop > 0 {
			p.ringRead = (p.ringRead + drop) % capN
			p.ringCount -= drop
		}
	}
	startIdx := 0
	if nSamp > capN {
		startIdx = nSamp - capN
		nSamp = capN
	}
	free := capN - p.ringCount
	if nSamp > free {
		drop := nSamp - free
		p.ringRead = (p.ringRead + drop) % capN
		p.ringCount -= drop
	}
	for i := 0; i < nSamp; i++ {
		off := (startIdx + i) * 2
		p.ring[p.ringWrite] = int16(uint16(pcm[off]) | uint16(pcm[off+1])<<8)
		p.ringWrite = (p.ringWrite + 1) % capN
	}
	p.ringCount += nSamp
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
