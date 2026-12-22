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

type winWaveOutStream struct {
	mu     sync.Mutex
	handle uintptr
}

func openWinWaveOut(devIndex uintptr, sampleRate int) *winWaveOutStream {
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
	return &winWaveOutStream{handle: handle}
}

func (s *winWaveOutStream) write(pcm []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle == 0 || len(pcm) == 0 {
		return
	}
	var pins runtime.Pinner
	pins.Pin(&pcm[0])
	hdr := &waveHdr{Data: uintptr(unsafe.Pointer(&pcm[0])), BufferLength: uint32(len(pcm))}
	pins.Pin(hdr)
	defer pins.Unpin()
	ptr, size := uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr)
	if r, _, _ := procWaveOutPrepareHdr.Call(s.handle, ptr, size); r != 0 {
		return
	}
	defer procWaveOutUnprepare.Call(s.handle, ptr, size)
	if r, _, _ := procWaveOutWrite.Call(s.handle, ptr, size); r != 0 {
		return
	}
	deadline := time.Now().Add(time.Second)
	for atomic.LoadUint32(&hdr.Flags)&1 == 0 {
		if time.Now().After(deadline) {
			procWaveOutReset.Call(s.handle)
			return
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func (s *winWaveOutStream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != 0 {
		procWaveOutReset.Call(s.handle)
		procWaveOutClose.Call(s.handle)
		s.handle = 0
	}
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
		// Match WASAPI output friendly name against WinMM waveOut device name prefix.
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
	if len(streams) == 1 {
		streams[0].write(pcm)
		return
	}
	var wg sync.WaitGroup
	for _, st := range streams {
		wg.Add(1)
		go func(s *winWaveOutStream) {
			defer wg.Done()
			s.write(pcm)
		}(st)
	}
	wg.Wait()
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
