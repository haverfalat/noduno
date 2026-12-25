//go:build windows

package audio

import (
	"math"
	"runtime"
	"syscall"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"

	"noduno/pkg/protocol"
)

func State(enabled bool) protocol.AudioState {
	state := protocol.AudioState{Enabled: enabled}
	if !visitOutputs(func(o protocol.Output, _ *wca.IAudioEndpointVolume) {
		state.Outputs = append(state.Outputs, o)
	}) {
		state.Message = "Windows audio service is unavailable."
	}
	visitInputs(func(in protocol.InputDevice) {
		state.Inputs = append(state.Inputs, in)
	})
	return state
}

func Set(s protocol.AudioSetting) bool {
	if s.Input != "" && s.Default {
		applied := false
		visitInputs(func(in protocol.InputDevice) {
			if in.ID == s.Input {
				applied = defaultEndpoint(in.ID)
			}
		})
		return applied
	}
	applied := false
	visitOutputs(func(o protocol.Output, volume *wca.IAudioEndpointVolume) {
		if o.ID != s.Output {
			return
		}
		if s.Default {
			applied = defaultEndpoint(o.ID)
			return
		}
		if volume != nil {
			ok := true
			if s.Muted != nil {
				ok = volume.SetMute(*s.Muted, nil) == nil
			}
			if s.Volume != nil {
				if *s.Volume >= 0 && *s.Volume <= 100 {
					ok = ok && volume.SetMasterVolumeLevelScalar(float32(*s.Volume)/100, nil) == nil
				} else {
					ok = false
				}
			}
			if s.Muted != nil || s.Volume != nil {
				applied = ok
			}
		}
	})
	return applied
}

func visitOutputs(visit func(protocol.Output, *wca.IAudioEndpointVolume)) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return false
		}
	}
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator) != nil || enumerator == nil {
		return false
	}
	defer enumerator.Release()
	var current *wca.IMMDevice
	var active string
	if enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &current) == nil && current != nil {
		_ = current.GetId(&active)
		current.Release()
	}
	var devices *wca.IMMDeviceCollection
	if enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &devices) != nil || devices == nil {
		return false
	}
	defer devices.Release()
	var count uint32
	if devices.GetCount(&count) != nil {
		return false
	}
	for i := uint32(0); i < count; i++ {
		var d *wca.IMMDevice
		if devices.Item(i, &d) != nil || d == nil {
			continue
		}
		visitEndpoint(d, active, visit)
		d.Release()
	}
	return true
}

func endpointName(d *wca.IMMDevice, fallback string) string {
	var store *wca.IPropertyStore
	if d.OpenPropertyStore(wca.STGM_READ, &store) != nil || store == nil {
		return fallback
	}
	defer store.Release()
	var name wca.PROPVARIANT
	if store.GetValue(&wca.PKEY_Device_FriendlyName, &name) != nil {
		return fallback
	}
	return consumeEndpointName(&name, fallback)
}

func consumeEndpointName(name *wca.PROPVARIANT, fallback string) string {
	if name.VT != ole.VT_LPWSTR || name.Val == 0 {
		return fallback
	}

	value := name.String()
	*name = wca.PROPVARIANT{}
	return value
}

func visitEndpoint(d *wca.IMMDevice, active string, visit func(protocol.Output, *wca.IAudioEndpointVolume)) {
	var o protocol.Output
	if d.GetId(&o.ID) != nil {
		return
	}
	o.Name = endpointName(d, o.ID)
	o.Default = o.ID == active
	o.Loopback = true
	var volume *wca.IAudioEndpointVolume

	hr, _, _ := syscall.SyscallN(d.VTable().Activate, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(wca.IID_IAudioEndpointVolume)), wca.CLSCTX_ALL, 0, uintptr(unsafe.Pointer(&volume)))
	if hr == 0 && volume != nil {
		defer volume.Release()
		var scalar float32
		if volume.GetMasterVolumeLevelScalar(&scalar) == nil {
			level := int(math.Round(float64(scalar) * 100))
			o.Volume = &level
			o.Adjustable = true
		}
		var muted bool
		if volume.GetMute(&muted) == nil {
			o.Muted = muted
			o.Mutable = true
		}
	}
	visit(o, volume)
}

func defaultEndpoint(id string) bool {
	clsid := ole.NewGUID("{870af99c-171d-4f9e-af0d-e63df40c2bc9}")
	iid := ole.NewGUID("{f8679f50-850a-41cf-9c72-430f290290c8}")
	var policy *ole.IUnknown
	if wca.CoCreateInstance(clsid, 0, wca.CLSCTX_ALL, iid, &policy) != nil {
		return false
	}
	defer policy.Release()
	name, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return false
	}
	const setDefaultEndpoint = 13
	methods := (*[14]uintptr)(unsafe.Pointer(policy.RawVTable))
	for _, role := range []uintptr{wca.EConsole, wca.EMultimedia} {
		hr, _, _ := syscall.SyscallN(methods[setDefaultEndpoint], uintptr(unsafe.Pointer(policy)), uintptr(unsafe.Pointer(name)), role)
		if int32(hr) < 0 {
			return false
		}
	}
	return true
}

func visitInputs(visit func(protocol.InputDevice)) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if status, ok := err.(*ole.OleError); !ok || status.Code() != 1 {
			return false
		}
	}
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator) != nil || enumerator == nil {
		return false
	}
	defer enumerator.Release()
	var current *wca.IMMDevice
	var active string
	if enumerator.GetDefaultAudioEndpoint(wca.ECapture, wca.EMultimedia, &current) == nil && current != nil {
		_ = current.GetId(&active)
		current.Release()
	}
	var devices *wca.IMMDeviceCollection
	if enumerator.EnumAudioEndpoints(wca.ECapture, wca.DEVICE_STATE_ACTIVE, &devices) != nil || devices == nil {
		return false
	}
	defer devices.Release()
	var count uint32
	if devices.GetCount(&count) != nil {
		return false
	}
	for i := uint32(0); i < count; i++ {
		var d *wca.IMMDevice
		if devices.Item(i, &d) != nil || d == nil {
			continue
		}
		var in protocol.InputDevice
		if d.GetId(&in.ID) == nil {
			in.Name = endpointName(d, in.ID)
			in.Default = in.ID == active
			in.Available = true
			in.SampleRate = 44100
			in.Channels = 1
			visit(in)
		}
		d.Release()
	}
	return true
}
