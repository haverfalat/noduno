//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	procWaveOutGetNumDevs  = winmm.NewProc("waveOutGetNumDevs")
	procWaveOutGetDevCapsW = winmm.NewProc("waveOutGetDevCapsW")
	procWaveOutOpen        = winmm.NewProc("waveOutOpen")
	procWaveOutClose       = winmm.NewProc("waveOutClose")
	procWaveOutPrepareHdr  = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutUnprepare   = winmm.NewProc("waveOutUnprepareHeader")
	procWaveOutWrite       = winmm.NewProc("waveOutWrite")
	procWaveOutReset       = winmm.NewProc("waveOutReset")
)

type waveOutCapsW struct {
	Mid           uint16
	Pid           uint16
	DriverVersion uint32
	Pname         [32]uint16
	Formats       uint32
	Channels      uint16
	Reserved1     uint16
	Support       uint32
}

const agentWinPlayBufs = 6

type winWaveOutStream struct {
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

func openWinWaveOut(devIndex uintptr, sampleRate int) *winWaveOutStream {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	wfx := waveFormatEx{
		FormatTag:      1, // WAVE_FORMAT_PCM
		Channels:       1,
		SamplesPerSec:  uint32(sampleRate),
		BitsPerSample:  16,
		BlockAlign:     2,
		AvgBytesPerSec: uint32(sampleRate * 2),
	}
	var handle uintptr
	if r, _, _ := procWaveOutOpen.Call(uintptr(unsafe.Pointer(&handle)), devIndex, uintptr(unsafe.Pointer(&wfx)), 0, 0, 0); r != 0 {
		return nil
	}
	bufBytes := ((sampleRate * 2 * 25) / 1000) &^ 1
	if bufBytes < 800 {
		bufBytes = 800
	}
	ringCap := ((sampleRate * 2 * 600) / 1000) &^ 1
	if ringCap < bufBytes*16 {
		ringCap = bufBytes * 16
	}
	s := &winWaveOutStream{
		handle:       handle,
		ring:         make([]byte, ringCap),
		prefillBytes: ((sampleRate * 2 * 80) / 1000) &^ 1,
		priming:      true,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
	go s.pump(bufBytes)
	return s
}

func (s *winWaveOutStream) pull(dst []byte) {
	want := len(dst)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.priming && s.ringCount >= s.prefillBytes {
		s.priming = false
	}
	got := 0
	if !s.priming && s.ringCount > 0 {
		got = min(s.ringCount, want)
		first := min(len(s.ring)-s.ringRead, got)
		copy(dst[:first], s.ring[s.ringRead:s.ringRead+first])
		if got > first {
			copy(dst[first:got], s.ring[:got-first])
		}
		s.ringRead = (s.ringRead + got) % len(s.ring)
		s.ringCount -= got
		if got >= 2 {
			s.lastSample = int16(uint16(dst[got-2]) | uint16(dst[got-1])<<8)
		}
	}
	if got < want {
		clear(dst[got:])
		remSamples := (want - got) / 2
		if remSamples > 32 {
			remSamples = 32
		}
		tail := int32(s.lastSample)
		for i := 0; i < remSamples; i++ {
			v := int16(tail * int32(remSamples-1-i) / int32(remSamples))
			u := uint16(v)
			dst[got+i*2] = byte(u)
			dst[got+i*2+1] = byte(u >> 8)
		}
		s.lastSample = 0
		if s.ringCount == 0 {
			s.priming = true
		}
	}
}

func (s *winWaveOutStream) pump(bufBytes int) {
	defer close(s.doneCh)
	const whdrDone = 0x00000001
	bufs := make([][]byte, agentWinPlayBufs)
	hdrs := make([]waveHdr, agentWinPlayBufs)
	var pins runtime.Pinner
	pins.Pin(&hdrs[0])
	prepared := 0
	for i := range hdrs {
		bufs[i] = make([]byte, bufBytes)
		pins.Pin(&bufs[i][0])
		hdrs[i] = waveHdr{Data: uintptr(unsafe.Pointer(&bufs[i][0])), BufferLength: uint32(bufBytes)}
		if r, _, _ := procWaveOutPrepareHdr.Call(s.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r != 0 {
			break
		}
		prepared++
		procWaveOutWrite.Call(s.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}
	defer func() {
		procWaveOutReset.Call(s.handle)
		for i := 0; i < prepared; i++ {
			procWaveOutUnprepare.Call(s.handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		procWaveOutClose.Call(s.handle)
		pins.Unpin()
	}()
	if prepared == 0 {
		return
	}
	idx := 0
	for {
		select {
		case <-s.stopCh:
			return
		default:
		}
		if atomic.LoadUint32(&hdrs[idx].Flags)&whdrDone != 0 {
			s.pull(bufs[idx])
			atomic.StoreUint32(&hdrs[idx].Flags, hdrs[idx].Flags&^whdrDone)
			procWaveOutWrite.Call(s.handle, uintptr(unsafe.Pointer(&hdrs[idx])), unsafe.Sizeof(hdrs[idx]))
			idx = (idx + 1) % prepared
			continue
		}
		time.Sleep(4 * time.Millisecond)
	}
}

func (s *winWaveOutStream) write(pcm []byte) {
	if len(pcm) < 2 {
		return
	}
	n := len(pcm) &^ 1
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	capN := len(s.ring)
	maxBacklog := (capN * 6) / 10
	if s.ringCount+n > maxBacklog {
		drop := ((s.ringCount + n) - (s.prefillBytes * 2)) &^ 1
		if drop > s.ringCount {
			drop = s.ringCount &^ 1
		}
		if drop > 0 {
			s.ringRead = (s.ringRead + drop) % capN
			s.ringCount -= drop
		}
	}
	if n > capN {
		pcm = pcm[n-capN:]
		n = capN
	}
	free := capN - s.ringCount
	if n > free {
		drop := ((n - free) + 1) &^ 1
		s.ringRead = (s.ringRead + drop) % capN
		s.ringCount -= drop
	}
	first := min(capN-s.ringWrite, n)
	copy(s.ring[s.ringWrite:s.ringWrite+first], pcm[:first])
	if n > first {
		copy(s.ring[:n-first], pcm[first:n])
	}
	s.ringWrite = (s.ringWrite + n) % capN
	s.ringCount += n
}

func (s *winWaveOutStream) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.stopCh)
	s.mu.Unlock()
	<-s.doneCh
}

type agentAudioPlayer struct {
	mu      sync.Mutex
	streams []*winWaveOutStream
}

func newAgentAudioPlayer(deviceID string, sampleRate int) (*agentAudioPlayer, error) {
	const waveMapper = ^uintptr(0)
	numDevs, _, _ := procWaveOutGetNumDevs.Call()

	var streams []*winWaveOutStream
	switch {
	case deviceID == "all" && numDevs > 0:
		for i := uintptr(0); i < numDevs; i++ {
			if st := openWinWaveOut(i, sampleRate); st != nil {
				streams = append(streams, st)
			}
		}
	case deviceID != "" && deviceID != "default" && deviceID != "all" && numDevs > 0:
		targetName := ""
		for _, o := range audioState(true).Outputs {
			if o.ID == deviceID {
				targetName = strings.ToLower(strings.TrimSpace(o.Name))
				break
			}
		}
		if targetName != "" {
			for i := uintptr(0); i < numDevs; i++ {
				var caps waveOutCapsW
				if r, _, _ := procWaveOutGetDevCapsW.Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps)); r == 0 {
					pname := strings.ToLower(strings.TrimSpace(syscall.UTF16ToString(caps.Pname[:])))
					if pname != "" && (strings.HasPrefix(targetName, pname) || strings.Contains(targetName, pname)) {
						if st := openWinWaveOut(i, sampleRate); st != nil {
							streams = append(streams, st)
							break
						}
					}
				}
			}
		}
	}

	if len(streams) == 0 {
		st := openWinWaveOut(waveMapper, sampleRate)
		if st == nil {
			return nil, fmt.Errorf("Windows waveOutOpen failed (no playback device available)")
		}
		streams = append(streams, st)
	}
	return &agentAudioPlayer{streams: streams}, nil
}

func (p *agentAudioPlayer) Write(pcm []byte) {
	if p == nil || len(pcm) == 0 {
		return
	}
	p.mu.Lock()
	streams := append([]*winWaveOutStream(nil), p.streams...)
	p.mu.Unlock()
	for _, st := range streams {
		st.write(pcm)
	}
}

func (p *agentAudioPlayer) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, st := range p.streams {
		st.close()
	}
	p.streams = nil
}
