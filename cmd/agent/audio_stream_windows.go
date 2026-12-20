//go:build windows

package main

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm                = windows.NewLazySystemDLL("winmm.dll")
	procWaveInOpen       = winmm.NewProc("waveInOpen")
	procWaveInClose      = winmm.NewProc("waveInClose")
	procWaveInPrepareHdr = winmm.NewProc("waveInPrepareHeader")
	procWaveInUnprepare  = winmm.NewProc("waveInUnprepareHeader")
	procWaveInAddBuffer  = winmm.NewProc("waveInAddBuffer")
	procWaveInStart      = winmm.NewProc("waveInStart")
	procWaveInReset      = winmm.NewProc("waveInReset")
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	Size           uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

func captureAudioPCM(_ string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	wfx := waveFormatEx{
		FormatTag:      1, // WAVE_FORMAT_PCM
		Channels:       1,
		SamplesPerSec:  uint32(sampleRate),
		BitsPerSample:  16,
		BlockAlign:     2,
		AvgBytesPerSec: uint32(sampleRate * 2),
	}
	var hwi uintptr
	const waveMapper = ^uintptr(0)
	if r, _, _ := procWaveInOpen.Call(uintptr(unsafe.Pointer(&hwi)), waveMapper, uintptr(unsafe.Pointer(&wfx)), 0, 0, 0); r != 0 {
		return fmt.Errorf("waveInOpen failed (code %d)", r)
	}
	bufSize := (sampleRate * 2 * latencyMs) / 1000
	if bufSize < 640 {
		bufSize = 640
	}
	const numBufs = 3
	bufs := make([][]byte, numBufs)
	hdrs := make([]waveHdr, numBufs)
	// WinMM retains the headers and PCM data until reset and unprepare.
	var pins runtime.Pinner
	pins.Pin(&hdrs[0])
	prepared := 0
	defer func() {
		procWaveInReset.Call(hwi)
		for i := 0; i < prepared; i++ {
			procWaveInUnprepare.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		procWaveInClose.Call(hwi)
		pins.Unpin()
	}()
	queue := func(i int) error {
		if code, _, _ := procWaveInAddBuffer.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); code != 0 {
			return fmt.Errorf("waveInAddBuffer failed (code %d)", code)
		}
		return nil
	}
	for i := range hdrs {
		bufs[i] = make([]byte, bufSize)
		pins.Pin(&bufs[i][0])
		hdrs[i] = waveHdr{Data: uintptr(unsafe.Pointer(&bufs[i][0])), BufferLength: uint32(bufSize)}
		if code, _, _ := procWaveInPrepareHdr.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); code != 0 {
			return fmt.Errorf("waveInPrepareHeader failed (code %d)", code)
		}
		prepared++
		if err := queue(i); err != nil {
			return err
		}
	}
	if code, _, _ := procWaveInStart.Call(hwi); code != 0 {
		return fmt.Errorf("waveInStart failed (code %d)", code)
	}

	const whdrDone = 0x00000001
	idx := 0
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		if hdrs[idx].Flags&whdrDone != 0 {
			n := int(hdrs[idx].BytesRecorded)
			if n > len(bufs[idx]) {
				return fmt.Errorf("invalid audio buffer length %d", n)
			}
			if n > 0 {
				if !onPCM(bufs[idx][:n]) {
					return nil
				}
			}
			hdrs[idx].Flags &^= whdrDone
			hdrs[idx].BytesRecorded = 0
			if err := queue(idx); err != nil {
				return err
			}
			idx = (idx + 1) % numBufs
			continue
		}
		time.Sleep(10 * time.Millisecond)
	}
}
