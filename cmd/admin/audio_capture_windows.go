//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	procAdminWaveInGetNumDevs  = waveOut.NewProc("waveInGetNumDevs")
	procAdminWaveInGetDevCapsW = waveOut.NewProc("waveInGetDevCapsW")
	procAdminWaveInOpen        = waveOut.NewProc("waveInOpen")
	procAdminWaveInClose       = waveOut.NewProc("waveInClose")
	procAdminWaveInPrepareHdr  = waveOut.NewProc("waveInPrepareHeader")
	procAdminWaveInUnprepare   = waveOut.NewProc("waveInUnprepareHeader")
	procAdminWaveInAddBuffer   = waveOut.NewProc("waveInAddBuffer")
	procAdminWaveInStart       = waveOut.NewProc("waveInStart")
	procAdminWaveInReset       = waveOut.NewProc("waveInReset")
)

type localMicDevice struct {
	ID      string
	Name    string
	Default bool
}

type winWaveInCapsW struct {
	Mid           uint16
	Pid           uint16
	DriverVersion uint32
	Pname         [32]uint16
	Formats       uint32
	Channels      uint16
	Reserved1     uint16
}

func listLocalMics() []localMicDevice {
	n, _, _ := procAdminWaveInGetNumDevs.Call()
	var out []localMicDevice
	for i := uintptr(0); i < n; i++ {
		var caps winWaveInCapsW
		if r, _, _ := procAdminWaveInGetDevCapsW.Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps)); r == 0 {
			name := strings.TrimSpace(syscall.UTF16ToString(caps.Pname[:]))
			if name == "" {
				name = fmt.Sprintf("Microphone %d", i+1)
			}
			out = append(out, localMicDevice{
				ID:      strconv.Itoa(int(i)),
				Name:    name,
				Default: i == 0,
			})
		}
	}
	return out
}

func captureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	format := waveOutFormat{
		tag:            1,
		channels:       1,
		sampleRate:     uint32(sampleRate),
		bytesPerSecond: uint32(sampleRate * 2),
		blockAlign:     2,
		bitsPerSample:  16,
	}
	devIdx := ^uintptr(0) // WAVE_MAPPER
	if deviceID != "" && deviceID != "default" {
		if idx, err := strconv.Atoi(deviceID); err == nil && idx >= 0 {
			devIdx = uintptr(idx)
		}
	}
	var hwi uintptr
	if r, _, _ := procAdminWaveInOpen.Call(uintptr(unsafe.Pointer(&hwi)), devIdx, uintptr(unsafe.Pointer(&format)), 0, 0, 0); r != 0 {
		return fmt.Errorf("local microphone waveInOpen failed (code %d)", r)
	}
	bufSize := (sampleRate * 2 * latencyMs) / 1000
	if bufSize < 640 {
		bufSize = 640
	}
	const numBufs = 3
	bufs := make([][]byte, numBufs)
	hdrs := make([]waveOutHeader, numBufs)
	var pins runtime.Pinner
	pins.Pin(&hdrs[0])
	prepared := 0
	defer func() {
		procAdminWaveInReset.Call(hwi)
		for i := 0; i < prepared; i++ {
			procAdminWaveInUnprepare.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		procAdminWaveInClose.Call(hwi)
		pins.Unpin()
	}()
	queue := func(i int) error {
		if code, _, _ := procAdminWaveInAddBuffer.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); code != 0 {
			return fmt.Errorf("waveInAddBuffer failed (code %d)", code)
		}
		return nil
	}
	for i := range hdrs {
		bufs[i] = make([]byte, bufSize)
		pins.Pin(&bufs[i][0])
		hdrs[i] = waveOutHeader{data: uintptr(unsafe.Pointer(&bufs[i][0])), length: uint32(bufSize)}
		if code, _, _ := procAdminWaveInPrepareHdr.Call(hwi, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); code != 0 {
			return fmt.Errorf("waveInPrepareHeader failed (code %d)", code)
		}
		prepared++
		if err := queue(i); err != nil {
			return err
		}
	}
	if code, _, _ := procAdminWaveInStart.Call(hwi); code != 0 {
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
		if hdrs[idx].flags&whdrDone != 0 {
			n := int(hdrs[idx].recorded)
			if n > 0 && n <= len(bufs[idx]) {
				if !onPCM(bufs[idx][:n]) {
					return nil
				}
			}
			hdrs[idx].flags &^= whdrDone
			hdrs[idx].recorded = 0
			if err := queue(idx); err != nil {
				return err
			}
			idx = (idx + 1) % numBufs
			continue
		}
		time.Sleep(10 * time.Millisecond)
	}
}
