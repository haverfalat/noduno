//go:build windows && amd64

package screen

import (
	"fmt"
	"image"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modD3D11           = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDev = modD3D11.NewProc("D3D11CreateDevice")

	iidIDXGIDevice = windows.GUID{
		Data1: 0x54EC77FA, Data2: 0x1377, Data3: 0x44E6,
		Data4: [8]byte{0x8C, 0x32, 0x88, 0xFD, 0x5F, 0x44, 0xC8, 0x4C},
	}

	iidIDXGIOutput1 = windows.GUID{
		Data1: 0x00CDDEA8, Data2: 0x939B, Data3: 0x4B83,
		Data4: [8]byte{0xA3, 0x40, 0xA6, 0x85, 0x22, 0x66, 0x66, 0xCC},
	}

	iidIDXGIOutput6 = windows.GUID{
		Data1: 0x068346E8, Data2: 0xAAEC, Data3: 0x4B84,
		Data4: [8]byte{0xAD, 0xD7, 0x13, 0x7F, 0x51, 0x3F, 0x77, 0xA1},
	}

	iidID3D11Texture2D = windows.GUID{
		Data1: 0x6F15AAF2, Data2: 0xD208, Data3: 0x4E89,
		Data4: [8]byte{0x9A, 0xB4, 0x48, 0x95, 0x35, 0xD3, 0x4F, 0x9C},
	}
)

const (
	dxgiErrorNotFound    = 0x887A0002
	dxgiErrorAccessLost  = 0x887A0026
	dxgiErrorWaitTimeout = 0x887A0027

	d3dDriverTypeHardware        = 1
	d3d11CreateDeviceBGRASupport = 0x20
	d3d11SDKVersion              = 7
	d3d11UsageStaging            = 3
	d3d11CPUAccessRead           = 0x20000
	d3d11MapRead                 = 1
	dxgiFormatR16G16B16A16Float  = 10
	dxgiFormatR10G10B10A2Unorm   = 24
	dxgiFormatR8G8B8A8Unorm      = 28
	dxgiFormatB8G8R8A8Unorm      = 87
)

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleCount    uint32
	SampleQuality  uint32
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11MappedSubresource struct {
	PData      uintptr
	RowPitch   uint32
	DepthPitch uint32
}

type dxgiOutduplFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPositionX          int32
	PointerPositionY          int32
	PointerVisible            int32
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type dxgiOutputDesc struct {
	DeviceName         [32]uint16
	DesktopCoordinates winRect
	AttachedToDesktop  int32
	Rotation           uint32
	Monitor            uintptr
}

type dxgiOutputDesc1 struct {
	DeviceName            [32]uint16
	DesktopCoordinates    winRect
	AttachedToDesktop     int32
	Rotation              uint32
	Monitor               uintptr
	BitsPerColor          uint32
	ColorSpace            uint32
	RedPrimary            [2]float32
	GreenPrimary          [2]float32
	BluePrimary           [2]float32
	WhitePoint            [2]float32
	MinLuminance          float32
	MaxLuminance          float32
	MaxFullFrameLuminance float32
}

func dxgiOutputNeedsColorConversion(out uintptr) bool {
	out6, hr := comQueryInterface(out, &iidIDXGIOutput6)
	if hr != 0 || out6 == 0 {
		return false
	}
	defer comRelease(&out6)
	var d1 dxgiOutputDesc1
	ghr, _, _ := syscall.SyscallN(comVtbl(out6, 27), out6, uintptr(unsafe.Pointer(&d1)))
	if uint32(ghr) != 0 {
		return false
	}
	// 0 = DXGI_COLOR_SPACE_RGB_FULL_G22_NONE_P709 (standard sRGB).
	// Non-zero (e.g. Windows 11 ACM / scRGB / HDR10) causes raw DXGI duplication
	// to appear dark and oversaturated, so fall back to DWM color-managed GDI BitBlt.
	return d1.ColorSpace != 0 || d1.BitsPerColor > 8
}

func comVtbl(obj uintptr, index int) uintptr {
	vtblPtr := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Pointer(vtblPtr + uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

func comQueryInterface(obj uintptr, iid *windows.GUID) (uintptr, uint32) {
	var out uintptr
	r, _, _ := syscall.SyscallN(comVtbl(obj, 0), obj, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, uint32(r)
}

func comRelease(obj *uintptr) {
	if obj != nil && *obj != 0 {
		syscall.SyscallN(comVtbl(*obj, 2), *obj)
		*obj = 0
	}
}

type dxgiCapturer struct {
	mu         sync.Mutex
	displayKey winRect
	dev        uintptr
	ctx        uintptr
	dupl       uintptr
	staging    uintptr
	srcW, srcH int
	srcFormat  uint32
	hasFrame   bool
	scaledBufs [2]*image.RGBA
	scaledSlot int
	lastScaleW int
	lastScaleH int
	skipUntil  time.Time
}

var (
	globalDXGIMu sync.Mutex
	globalDXGIs  = map[winRect]*dxgiCapturer{}
)

func getDXGICapturer(target winRect) *dxgiCapturer {
	globalDXGIMu.Lock()
	defer globalDXGIMu.Unlock()
	if d, ok := globalDXGIs[target]; ok {
		return d
	}
	d := &dxgiCapturer{displayKey: target}
	globalDXGIs[target] = d
	return d
}

func (d *dxgiCapturer) resetLocked() {
	comRelease(&d.staging)
	comRelease(&d.dupl)
	comRelease(&d.ctx)
	comRelease(&d.dev)
	d.srcW, d.srcH = 0, 0
	d.srcFormat = 0
	d.hasFrame = false
	d.scaledBufs = [2]*image.RGBA{}
	d.scaledSlot = 0
}

func (d *dxgiCapturer) initForRectLocked(target winRect) error {
	d.resetLocked()
	if modD3D11.Load() != nil {
		return fmt.Errorf("d3d11 unavailable")
	}
	var dev, ctx uintptr
	var fl uint32
	hr, _, _ := procD3D11CreateDev.Call(
		0,
		d3dDriverTypeHardware,
		0,
		d3d11CreateDeviceBGRASupport,
		0, 0,
		d3d11SDKVersion,
		uintptr(unsafe.Pointer(&dev)),
		uintptr(unsafe.Pointer(&fl)),
		uintptr(unsafe.Pointer(&ctx)),
	)
	if uint32(hr) != 0 || dev == 0 || ctx == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("D3D11CreateDevice failed: 0x%x", uint32(hr))
	}

	dxgiDev, qhr := comQueryInterface(dev, &iidIDXGIDevice)
	if qhr != 0 || dxgiDev == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("QueryInterface IDXGIDevice: 0x%x", qhr)
	}
	defer comRelease(&dxgiDev)

	var adapter uintptr
	ahr, _, _ := syscall.SyscallN(comVtbl(dxgiDev, 7), dxgiDev, uintptr(unsafe.Pointer(&adapter)))
	if uint32(ahr) != 0 || adapter == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("GetAdapter: 0x%x", uint32(ahr))
	}
	defer comRelease(&adapter)

	var chosenOut uintptr
	for idx := uint32(0); idx < 16; idx++ {
		var out uintptr

		ehr, _, _ := syscall.SyscallN(comVtbl(adapter, 7), adapter, uintptr(idx), uintptr(unsafe.Pointer(&out)))
		if uint32(ehr) == dxgiErrorNotFound || uint32(ehr) != 0 || out == 0 {
			break
		}
		var odesc dxgiOutputDesc

		dhr, _, _ := syscall.SyscallN(comVtbl(out, 7), out, uintptr(unsafe.Pointer(&odesc)))
		if uint32(dhr) == 0 && odesc.AttachedToDesktop != 0 && odesc.DesktopCoordinates == target {
			chosenOut = out
			break
		}
		comRelease(&out)
	}
	if chosenOut == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("no DXGI output matching rect %+v", target)
	}
	defer comRelease(&chosenOut)

	if dxgiOutputNeedsColorConversion(chosenOut) {
		comRelease(&ctx)
		comRelease(&dev)
		d.skipUntil = time.Now().Add(30 * time.Second)
		return fmt.Errorf("dxgi output uses advanced color/HDR; using color-managed GDI fallback")
	}

	out1, o1hr := comQueryInterface(chosenOut, &iidIDXGIOutput1)
	if o1hr != 0 || out1 == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("IDXGIOutput1 unsupported: 0x%x", o1hr)
	}
	defer comRelease(&out1)

	var dupl uintptr
	duplHR, _, _ := syscall.SyscallN(comVtbl(out1, 22), out1, dev, uintptr(unsafe.Pointer(&dupl)))
	if uint32(duplHR) != 0 || dupl == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("DuplicateOutput: 0x%x", uint32(duplHR))
	}

	d.dev = dev
	d.ctx = ctx
	d.dupl = dupl
	d.displayKey = target
	return nil
}

func captureDXGI(target winRect, scale float64) (*image.RGBA, error) {
	d := getDXGICapturer(target)
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.skipUntil.IsZero() && time.Now().Before(d.skipUntil) {
		return nil, fmt.Errorf("dxgi skipped for advanced color/HDR display")
	}

	for attempt := 0; attempt < 2; attempt++ {
		if d.dupl == 0 || d.displayKey != target {
			if err := d.initForRectLocked(target); err != nil {
				return nil, err
			}
		}

		waitMS := uint32(8)
		if !d.hasFrame {
			waitMS = 100
		}
		var fi dxgiOutduplFrameInfo
		var res uintptr

		hrRaw, _, _ := syscall.SyscallN(comVtbl(d.dupl, 8), d.dupl, uintptr(waitMS), uintptr(unsafe.Pointer(&fi)), uintptr(unsafe.Pointer(&res)))
		hr := uint32(hrRaw)

		if hr == dxgiErrorWaitTimeout {
			if d.hasFrame && d.staging != 0 {
				dstW := max(1, int(float64(d.srcW)*scale))
				dstH := max(1, int(float64(d.srcH)*scale))
				if cur := d.scaledBufs[d.scaledSlot]; cur != nil && d.lastScaleW == dstW && d.lastScaleH == dstH {
					return cur, nil
				}
				return d.mapStagingLocked(scale)
			}
			return nil, fmt.Errorf("dxgi initial frame timeout")
		}
		if hr == dxgiErrorAccessLost || hr != 0 {
			d.resetLocked()
			continue
		}

		if fi.LastPresentTime == 0 && d.hasFrame && d.staging != 0 {
			comRelease(&res)
			syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)
			dstW := max(1, int(float64(d.srcW)*scale))
			dstH := max(1, int(float64(d.srcH)*scale))
			if cur := d.scaledBufs[d.scaledSlot]; cur != nil && d.lastScaleW == dstW && d.lastScaleH == dstH {
				return cur, nil
			}
			return d.mapStagingLocked(scale)
		}

		tex, thr := comQueryInterface(res, &iidID3D11Texture2D)
		comRelease(&res)
		if thr != 0 || tex == 0 {
			syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)
			d.resetLocked()
			continue
		}

		var desc d3d11Texture2DDesc

		syscall.SyscallN(comVtbl(tex, 10), tex, uintptr(unsafe.Pointer(&desc)))
		if desc.Width == 0 || desc.Height == 0 || !isSupportedDXGIFormat(desc.Format) {
			comRelease(&tex)
			syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)
			d.resetLocked()
			return nil, fmt.Errorf("unsupported dxgi format %d", desc.Format)
		}

		if d.staging == 0 || d.srcW != int(desc.Width) || d.srcH != int(desc.Height) || d.srcFormat != desc.Format {
			comRelease(&d.staging)
			stDesc := d3d11Texture2DDesc{
				Width:          desc.Width,
				Height:         desc.Height,
				MipLevels:      1,
				ArraySize:      1,
				Format:         desc.Format,
				SampleCount:    1,
				SampleQuality:  0,
				Usage:          d3d11UsageStaging,
				BindFlags:      0,
				CPUAccessFlags: d3d11CPUAccessRead,
				MiscFlags:      0,
			}
			var staging uintptr

			chr, _, _ := syscall.SyscallN(comVtbl(d.dev, 5), d.dev, uintptr(unsafe.Pointer(&stDesc)), 0, uintptr(unsafe.Pointer(&staging)))
			if uint32(chr) != 0 || staging == 0 {
				comRelease(&tex)
				syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)
				d.resetLocked()
				return nil, fmt.Errorf("CreateTexture2D staging failed: 0x%x", uint32(chr))
			}
			d.staging = staging
			d.srcW = int(desc.Width)
			d.srcH = int(desc.Height)
			d.srcFormat = desc.Format
		}

		syscall.SyscallN(comVtbl(d.ctx, 47), d.ctx, d.staging, tex)
		comRelease(&tex)

		syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)

		d.hasFrame = true
		return d.mapStagingLocked(scale)
	}
	return nil, fmt.Errorf("dxgi capture unavailable")
}
