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

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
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
	Kind    string // "input" or "output"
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
	var out []localMicDevice
	n, _, _ := procAdminWaveInGetNumDevs.Call()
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
				Kind:    "input",
				Default: i == 0,
			})
		}
	}
	out = append(out, listLocalOutputsWindows()...)
	return out
}

func listLocalOutputsWindows() []localMicDevice {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return nil
		}
	}
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return nil
	}
	defer enumerator.Release()
	var defID string
	var defDev *wca.IMMDevice
	if enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &defDev) == nil && defDev != nil {
		_ = defDev.GetId(&defID)
		defDev.Release()
	}
	var col *wca.IMMDeviceCollection
	if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &col); err != nil {
		return nil
	}
	defer col.Release()
	var count uint32
	if err := col.GetCount(&count); err != nil {
		return nil
	}
	var res []localMicDevice
	for i := uint32(0); i < count; i++ {
		var dev *wca.IMMDevice
		if col.Item(i, &dev) != nil || dev == nil {
			continue
		}
		var id string
		_ = dev.GetId(&id)
		name := fmt.Sprintf("Output %d", i+1)
		var store *wca.IPropertyStore
		if dev.OpenPropertyStore(wca.STGM_READ, &store) == nil && store != nil {
			var pv wca.PROPVARIANT
			if store.GetValue(&wca.PKEY_Device_FriendlyName, &pv) == nil {
				if s := strings.TrimSpace(pv.String()); s != "" {
					name = s
				}
				_ = pv.Clear()
			}
			store.Release()
		}
		dev.Release()
		if id != "" {
			res = append(res, localMicDevice{
				ID:      "out:" + id,
				Name:    name,
				Kind:    "output",
				Default: id == defID,
			})
		}
	}
	return res
}

func captureLocalOutputWindows(outID string, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return err
	}
	defer enumerator.Release()
	var endpoint *wca.IMMDevice
	if outID == "" || outID == "default" {
		if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &endpoint); err != nil {
			return err
		}
	} else {
		var outputs *wca.IMMDeviceCollection
		if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &outputs); err != nil {
			return err
		}
		defer outputs.Release()
		var count uint32
		if err := outputs.GetCount(&count); err != nil {
			return err
		}
		for i := uint32(0); i < count; i++ {
			var dev *wca.IMMDevice
			if outputs.Item(i, &dev) != nil || dev == nil {
				continue
			}
			var id string
			if dev.GetId(&id) == nil && id == outID {
				endpoint = dev
				break
			}
			dev.Release()
		}
	}
	if endpoint == nil {
		return fmt.Errorf("local playback output is unavailable")
	}
	defer endpoint.Release()

	var audio *wca.IAudioClient
	// go-wca 0.3 passes CLSCTX by reference; IMMDevice.Activate expects it by value.
	hr, _, _ := syscall.SyscallN(endpoint.VTable().Activate, uintptr(unsafe.Pointer(endpoint)),
		uintptr(unsafe.Pointer(wca.IID_IAudioClient)), wca.CLSCTX_ALL, 0, uintptr(unsafe.Pointer(&audio)))
	if hr != 0 || audio == nil {
		return fmt.Errorf("open local playback endpoint: HRESULT %#x", hr)
	}
	defer audio.Release()
	format := wca.WAVEFORMATEX{
		WFormatTag: 1, NChannels: 1, NSamplesPerSec: uint32(sampleRate),
		NAvgBytesPerSec: uint32(2 * sampleRate), NBlockAlign: 2, WBitsPerSample: 16,
	}
	flags := uint32(wca.AUDCLNT_STREAMFLAGS_LOOPBACK | wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY)
	bufDurMS := max(250, latencyMS*3)
	if err := audio.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, wca.REFERENCE_TIME(bufDurMS*10000), 0, &format, nil); err != nil {
		return fmt.Errorf("start local WASAPI loopback capture: %w", err)
	}
	var capture *wca.IAudioCaptureClient
	if err := audio.GetService(wca.IID_IAudioCaptureClient, &capture); err != nil {
		return err
	}
	defer capture.Release()
	if err := audio.Start(); err != nil {
		return err
	}
	defer audio.Stop()

	targetBytes := max(1280, ((sampleRate*2*max(25, min(60, latencyMS/2)))/1000)&^1)
	var accum []byte
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
		}
		for {
			var pending uint32
			if err := capture.GetNextPacketSize(&pending); err != nil {
				return err
			}
			if pending == 0 {
				break
			}
			var data *byte
			var frames, packetFlags uint32
			var deviceTime, clock uint64
			if err := capture.GetBuffer(&data, &frames, &packetFlags, &deviceTime, &clock); err != nil {
				return err
			}
			if frames > uint32(sampleRate*2) {
				_ = capture.ReleaseBuffer(frames)
				return fmt.Errorf("invalid WASAPI packet length")
			}
			nBytes := int(frames) * 2
			if packetFlags&wca.AUDCLNT_BUFFERFLAGS_SILENT == 0 && data != nil {
				accum = append(accum, unsafe.Slice(data, nBytes)...)
			} else if nBytes > 0 {
				accum = append(accum, make([]byte, nBytes)...)
			}
			if err := capture.ReleaseBuffer(frames); err != nil {
				return err
			}
			for len(accum) >= targetBytes {
				chunk := make([]byte, targetBytes)
				copy(chunk, accum[:targetBytes])
				accum = accum[targetBytes:]
				if !onPCM(chunk) {
					return nil
				}
			}
		}
	}
}

func captureLocalMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if strings.HasPrefix(deviceID, "out:") {
		return captureLocalOutputWindows(strings.TrimPrefix(deviceID, "out:"), sampleRate, latencyMs, stop, onPCM)
	}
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
