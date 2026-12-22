package main

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func captureOutputPCM(deviceID string, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if deviceID == "all" {
		return captureAllOutputsWindows(sampleRate, latencyMS, stop, onPCM)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()
	var devices *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &devices); err != nil {
		return err
	}
	defer devices.Release()
	var endpoint *wca.IMMDevice
	if deviceID == "" {
		if err := devices.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &endpoint); err != nil {
			return err
		}
	} else {
		var outputs *wca.IMMDeviceCollection
		if err := devices.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &outputs); err != nil {
			return err
		}
		defer outputs.Release()
		var count uint32
		if err := outputs.GetCount(&count); err != nil {
			return err
		}
		for i := uint32(0); i < count; i++ {
			var output *wca.IMMDevice
			if err := outputs.Item(i, &output); err != nil {
				continue
			}
			var id string
			if output.GetId(&id) == nil && id == deviceID {
				endpoint = output
				break
			}
			output.Release()
		}
	}
	if endpoint == nil {
		return fmt.Errorf("playback output is unavailable")
	}
	defer endpoint.Release()
	return captureOutputEndpoint(endpoint, sampleRate, latencyMS, stop, onPCM)
}

func captureAllOutputsWindows(sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	runtime.LockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			runtime.UnlockOSThread()
			return err
		}
	}
	var devices *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &devices); err != nil {
		ole.CoUninitialize()
		runtime.UnlockOSThread()
		return err
	}
	var outputs *wca.IMMDeviceCollection
	if err := devices.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &outputs); err != nil {
		devices.Release()
		ole.CoUninitialize()
		runtime.UnlockOSThread()
		return err
	}
	var count uint32
	_ = outputs.GetCount(&count)
	var ids []string
	for i := uint32(0); i < count; i++ {
		var out *wca.IMMDevice
		if outputs.Item(i, &out) == nil && out != nil {
			var id string
			if out.GetId(&id) == nil && id != "" {
				ids = append(ids, id)
			}
			out.Release()
		}
	}
	outputs.Release()
	devices.Release()
	ole.CoUninitialize()
	runtime.UnlockOSThread()

	if len(ids) == 0 {
		return fmt.Errorf("no active playback outputs")
	}
	if len(ids) == 1 {
		return captureOutputPCM(ids[0], sampleRate, latencyMS, stop, onPCM)
	}

	var mu sync.Mutex
	queues := make([][]int16, len(ids))
	subStop := make(chan struct{})
	stopOnce := sync.OnceFunc(func() { close(subStop) })
	defer stopOnce()

	for idx, id := range ids {
		i, devID := idx, id
		go func() {
			_ = captureOutputPCM(devID, sampleRate, latencyMS, subStop, func(pcm []byte) bool {
				samples := len(pcm) / 2
				mu.Lock()
				for j := 0; j < samples; j++ {
					s := int16(uint16(pcm[j*2]) | uint16(pcm[j*2+1])<<8)
					queues[i] = append(queues[i], s)
				}
				if len(queues[i]) > sampleRate {
					queues[i] = queues[i][len(queues[i])-sampleRate:]
				}
				mu.Unlock()
				return true
			})
		}()
	}

	stepMS := 25
	tick := time.NewTicker(time.Duration(stepMS) * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case <-stop:
			return nil
		case <-tick.C:
		}
		mu.Lock()
		n := 0
		for _, q := range queues {
			if len(q) > n {
				n = len(q)
			}
		}
		if n == 0 {
			mu.Unlock()
			continue
		}
		outBytes := make([]byte, n*2)
		for j := 0; j < n; j++ {
			var sum int32
			for i := range queues {
				if j < len(queues[i]) {
					sum += int32(queues[i][j])
				}
			}
			if sum > 32767 {
				sum = 32767
			} else if sum < -32768 {
				sum = -32768
			}
			u := uint16(int16(sum))
			outBytes[j*2] = byte(u)
			outBytes[j*2+1] = byte(u >> 8)
		}
		for i := range queues {
			if len(queues[i]) <= n {
				queues[i] = queues[i][:0]
			} else {
				queues[i] = queues[i][n:]
			}
		}
		mu.Unlock()
		if !onPCM(outBytes) {
			return nil
		}
	}
}

func captureOutputEndpoint(endpoint *wca.IMMDevice, sampleRate, latencyMS int, stop <-chan struct{}, onPCM func([]byte) bool) error {

	var audio *wca.IAudioClient
	// go-wca 0.3 passes CLSCTX by reference. IMMDevice.Activate expects it by value.
	hr, _, _ := syscall.SyscallN(endpoint.VTable().Activate, uintptr(unsafe.Pointer(endpoint)),
		uintptr(unsafe.Pointer(wca.IID_IAudioClient)), wca.CLSCTX_ALL, 0, uintptr(unsafe.Pointer(&audio)))
	if hr != 0 || audio == nil {
		return fmt.Errorf("open playback endpoint: HRESULT %#x", hr)
	}
	defer audio.Release()
	format := wca.WAVEFORMATEX{
		WFormatTag: 1, NChannels: 1, NSamplesPerSec: uint32(sampleRate),
		NAvgBytesPerSec: uint32(2 * sampleRate), NBlockAlign: 2, WBitsPerSample: 16,
	}
	flags := uint32(wca.AUDCLNT_STREAMFLAGS_LOOPBACK | wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY)
	bufDurMS := max(250, latencyMS*3)
	if err := audio.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, wca.REFERENCE_TIME(bufDurMS*10000), 0, &format, nil); err != nil {
		return fmt.Errorf("start WASAPI playback capture: %w", err)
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
