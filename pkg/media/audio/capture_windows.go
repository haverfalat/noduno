//go:build windows

package audio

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
	"golang.org/x/sys/windows"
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

type winWaveInCapsW struct {
	Mid           uint16
	Pid           uint16
	DriverVersion uint32
	Pname         [32]uint16
	Formats       uint32
	Channels      uint16
	Reserved1     uint16
}

var (
	winmm                 = windows.NewLazySystemDLL("winmm.dll")
	procWaveInGetNumDevs  = winmm.NewProc("waveInGetNumDevs")
	procWaveInGetDevCapsW = winmm.NewProc("waveInGetDevCapsW")
	procWaveInOpen        = winmm.NewProc("waveInOpen")
	procWaveInClose       = winmm.NewProc("waveInClose")
	procWaveInPrepareHdr  = winmm.NewProc("waveInPrepareHeader")
	procWaveInUnprepare   = winmm.NewProc("waveInUnprepareHeader")
	procWaveInAddBuffer   = winmm.NewProc("waveInAddBuffer")
	procWaveInStart       = winmm.NewProc("waveInStart")
	procWaveInReset       = winmm.NewProc("waveInReset")
)

func ListWinInputs() []CaptureDevice {
	var out []CaptureDevice
	n, _, _ := procWaveInGetNumDevs.Call()
	for i := uintptr(0); i < n; i++ {
		var caps winWaveInCapsW
		if r, _, _ := procWaveInGetDevCapsW.Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps)); r != 0 {
			continue
		}
		name := strings.TrimSpace(syscall.UTF16ToString(caps.Pname[:]))
		if name == "" {
			name = fmt.Sprintf("Microphone %d", i+1)
		}
		out = append(out, CaptureDevice{
			ID:      strconv.Itoa(int(i)),
			Name:    name,
			Kind:    "input",
			Default: i == 0,
		})
	}
	return out
}

func ListWinOutputs() []CaptureDevice {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if st, ok := err.(*ole.OleError); !ok || st.Code() != 1 {
			return nil
		}
	}
	defer ole.CoUninitialize()

	var devices *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &devices); err != nil {
		return nil
	}
	defer devices.Release()

	var defID string
	var defEp *wca.IMMDevice
	if devices.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &defEp) == nil && defEp != nil {
		_ = defEp.GetId(&defID)
		defEp.Release()
	}

	var collection *wca.IMMDeviceCollection
	if err := devices.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &collection); err != nil {
		return nil
	}
	defer collection.Release()

	var count uint32
	if err := collection.GetCount(&count); err != nil {
		return nil
	}
	var res []CaptureDevice
	for i := uint32(0); i < count; i++ {
		var ep *wca.IMMDevice
		if err := collection.Item(i, &ep); err != nil {
			continue
		}
		var id string
		_ = ep.GetId(&id)
		name := fmt.Sprintf("Output %d", i+1)
		var ps *wca.IPropertyStore
		if ep.OpenPropertyStore(wca.STGM_READ, &ps) == nil && ps != nil {
			var pv wca.PROPVARIANT
			if ps.GetValue(&wca.PKEY_Device_FriendlyName, &pv) == nil {
				if s := strings.TrimSpace(pv.String()); s != "" {
					name = s
				}
			}
			ps.Release()
		}
		ep.Release()
		if id != "" {
			res = append(res, CaptureDevice{
				ID:      "out:" + id,
				Name:    name,
				Kind:    "output",
				Default: id == defID,
			})
		}
	}
	return res
}

func CaptureWinMic(deviceID string, sampleRate, latencyMs int, stop <-chan struct{}, onPCM func([]byte) bool) error {
	if strings.HasPrefix(deviceID, "out:") {
		outID := strings.TrimPrefix(deviceID, "out:")
		if outID == "default" {
			outID = ""
		}
		return CaptureWinOutput(outID, sampleRate, latencyMs, stop, onPCM)
	}
	wfx := waveFormatEx{
		FormatTag:      1,
		Channels:       1,
		SamplesPerSec:  uint32(sampleRate),
		BitsPerSample:  16,
		BlockAlign:     2,
		AvgBytesPerSec: uint32(sampleRate * 2),
	}
	devIdx := ^uintptr(0)
	if deviceID != "" && deviceID != "default" {
		if idx, err := strconv.Atoi(deviceID); err == nil && idx >= 0 {
			devIdx = uintptr(idx)
		}
	}
	var hwi uintptr
	if r, _, _ := procWaveInOpen.Call(uintptr(unsafe.Pointer(&hwi)), devIdx, uintptr(unsafe.Pointer(&wfx)), 0, 0, 0); r != 0 {
		return fmt.Errorf("waveInOpen failed (code %d)", r)
	}
	bufSize := max(640, (sampleRate*2*latencyMs)/1000)
	const numBufs = 3
	bufs := make([][]byte, numBufs)
	hdrs := make([]waveHdr, numBufs)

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
			if n > 0 && !onPCM(bufs[idx][:n]) {
				return nil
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
