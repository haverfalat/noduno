//go:build windows && amd64

package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modD3D11            = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDev  = modD3D11.NewProc("D3D11CreateDevice")

	// {54EC77FA-1377-44E6-8C32-88FD5F44C84C}
	iidIDXGIDevice = windows.GUID{
		Data1: 0x54EC77FA, Data2: 0x1377, Data3: 0x44E6,
		Data4: [8]byte{0x8C, 0x32, 0x88, 0xFD, 0x5F, 0x44, 0xC8, 0x4C},
	}
	// {00CDDEA8-939B-4B83-A340-A685226666CC}
	iidIDXGIOutput1 = windows.GUID{
		Data1: 0x00CDDEA8, Data2: 0x939B, Data3: 0x4B83,
		Data4: [8]byte{0xA3, 0x40, 0xA6, 0x85, 0x22, 0x66, 0x66, 0xCC},
	}
	// {6F15AAF2-D208-4E89-9AB4-489535D34F9C}
	iidID3D11Texture2D = windows.GUID{
		Data1: 0x6F15AAF2, Data2: 0xD208, Data3: 0x4E89,
		Data4: [8]byte{0x9A, 0xB4, 0x48, 0x95, 0x35, 0xD3, 0x4F, 0x9C},
	}
)

const (
	dxgiErrorNotFound    = 0x887A0002
	dxgiErrorAccessLost  = 0x887A0026
	dxgiErrorWaitTimeout = 0x887A0027

	d3dDriverTypeHardware          = 1
	d3d11CreateDeviceBGRASupport   = 0x20
	d3d11SDKVersion                = 7
	d3d11UsageStaging              = 3
	d3d11CPUAccessRead             = 0x20000
	d3d11MapRead                   = 1
	dxgiFormatB8G8R8A8Unorm        = 87
)

// d3d11Texture2DDesc matches C D3D11_TEXTURE2D_DESC (44 bytes).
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

// d3d11MappedSubresource matches C D3D11_MAPPED_SUBRESOURCE (16 bytes on amd64).
type d3d11MappedSubresource struct {
	PData      uintptr
	RowPitch   uint32
	DepthPitch uint32
}

// dxgiOutduplFrameInfo matches C DXGI_OUTDUPL_FRAME_INFO (48 bytes).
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

// dxgiOutputDesc matches C DXGI_OUTPUT_DESC (96 bytes on amd64).
type dxgiOutputDesc struct {
	DeviceName         [32]uint16 // 64 bytes
	DesktopCoordinates winRect    // 16 bytes (offset 64)
	AttachedToDesktop  int32      // 4 bytes  (offset 80)
	Rotation           uint32     // 4 bytes
	Monitor            uintptr    // 8 bytes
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
	hasFrame   bool
	lastScaled *image.RGBA
	lastScaleW int
	lastScaleH int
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
	d.hasFrame = false
	d.lastScaled = nil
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

	// IDXGIDevice::GetAdapter is slot 7
	var adapter uintptr
	ahr, _, _ := syscall.SyscallN(comVtbl(dxgiDev, 7), dxgiDev, uintptr(unsafe.Pointer(&adapter)))
	if uint32(ahr) != 0 || adapter == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("GetAdapter: 0x%x", uint32(ahr))
	}
	defer comRelease(&adapter)

	// Find exact matching IDXGIOutput by physical desktop coordinates.
	// Never silently fall back to output 0, otherwise capturing Monitor 2 on a
	// secondary adapter/GPU would return Monitor 1 instead of falling back to GDI BitBlt.
	var chosenOut uintptr
	for idx := uint32(0); idx < 16; idx++ {
		var out uintptr
		// IDXGIAdapter::EnumOutputs is slot 7
		ehr, _, _ := syscall.SyscallN(comVtbl(adapter, 7), adapter, uintptr(idx), uintptr(unsafe.Pointer(&out)))
		if uint32(ehr) == dxgiErrorNotFound || uint32(ehr) != 0 || out == 0 {
			break
		}
		var odesc dxgiOutputDesc
		// IDXGIOutput::GetDesc is slot 7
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

	out1, o1hr := comQueryInterface(chosenOut, &iidIDXGIOutput1)
	if o1hr != 0 || out1 == 0 {
		comRelease(&ctx)
		comRelease(&dev)
		return fmt.Errorf("IDXGIOutput1 unsupported: 0x%x", o1hr)
	}
	defer comRelease(&out1)

	// IDXGIOutput1::DuplicateOutput is slot 22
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

// captureDXGI captures a display directly from the Windows GPU Desktop Duplication API in <2ms.
// Uses one persistent DXGI capturer per monitor so multi-monitor compositing and switching never thrash or flash.
func captureDXGI(target winRect, scale float64) (*image.RGBA, error) {
	d := getDXGICapturer(target)
	d.mu.Lock()
	defer d.mu.Unlock()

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
		// IDXGIOutputDuplication::AcquireNextFrame is slot 8
		hrRaw, _, _ := syscall.SyscallN(comVtbl(d.dupl, 8), d.dupl, uintptr(waitMS), uintptr(unsafe.Pointer(&fi)), uintptr(unsafe.Pointer(&res)))
		hr := uint32(hrRaw)

		if hr == dxgiErrorWaitTimeout {
			if d.hasFrame && d.staging != 0 {
				dstW := max(1, int(float64(d.srcW)*scale))
				dstH := max(1, int(float64(d.srcH)*scale))
				if d.lastScaled != nil && d.lastScaleW == dstW && d.lastScaleH == dstH {
					return d.lastScaled, nil
				}
				return d.mapStagingLocked(scale)
			}
			return nil, fmt.Errorf("dxgi initial frame timeout")
		}
		if hr == dxgiErrorAccessLost || hr != 0 {
			d.resetLocked()
			continue
		}

		// When only pointer metadata updated (LastPresentTime == 0) and we already have a staging frame,
		// release immediately and reuse cached texture unless this is our first frame.
		if fi.LastPresentTime == 0 && d.hasFrame && d.staging != 0 {
			comRelease(&res)
			syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl) // ReleaseFrame = slot 14
			dstW := max(1, int(float64(d.srcW)*scale))
			dstH := max(1, int(float64(d.srcH)*scale))
			if d.lastScaled != nil && d.lastScaleW == dstW && d.lastScaleH == dstH {
				return d.lastScaled, nil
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
		// ID3D11Texture2D::GetDesc is slot 10
		syscall.SyscallN(comVtbl(tex, 10), tex, uintptr(unsafe.Pointer(&desc)))
		if desc.Width == 0 || desc.Height == 0 || desc.Format != dxgiFormatB8G8R8A8Unorm {
			comRelease(&tex)
			syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)
			d.resetLocked()
			return nil, fmt.Errorf("unsupported dxgi format %d", desc.Format)
		}

		if d.staging == 0 || d.srcW != int(desc.Width) || d.srcH != int(desc.Height) {
			comRelease(&d.staging)
			stDesc := d3d11Texture2DDesc{
				Width:          desc.Width,
				Height:         desc.Height,
				MipLevels:      1,
				ArraySize:      1,
				Format:         dxgiFormatB8G8R8A8Unorm,
				SampleCount:    1,
				SampleQuality:  0,
				Usage:          d3d11UsageStaging,
				BindFlags:      0,
				CPUAccessFlags: d3d11CPUAccessRead,
				MiscFlags:      0,
			}
			var staging uintptr
			// ID3D11Device::CreateTexture2D is slot 5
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
		}

		// ID3D11DeviceContext::CopyResource is slot 47
		syscall.SyscallN(comVtbl(d.ctx, 47), d.ctx, d.staging, tex)
		comRelease(&tex)
		// IDXGIOutputDuplication::ReleaseFrame is slot 14
		syscall.SyscallN(comVtbl(d.dupl, 14), d.dupl)

		d.hasFrame = true
		return d.mapStagingLocked(scale)
	}
	return nil, fmt.Errorf("dxgi capture unavailable")
}

func (d *dxgiCapturer) mapStagingLocked(scale float64) (*image.RGBA, error) {
	var mapped d3d11MappedSubresource
	// ID3D11DeviceContext::Map is slot 14
	mhr, _, _ := syscall.SyscallN(comVtbl(d.ctx, 14), d.ctx, d.staging, 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if uint32(mhr) != 0 || mapped.PData == 0 {
		return nil, fmt.Errorf("D3D11 Map failed: 0x%x", uint32(mhr))
	}
	// ID3D11DeviceContext::Unmap is slot 15
	defer syscall.SyscallN(comVtbl(d.ctx, 15), d.ctx, d.staging, 0)

	pitch := int(mapped.RowPitch)
	if pitch < d.srcW*4 {
		return nil, fmt.Errorf("invalid row pitch %d", pitch)
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(mapped.PData)), d.srcH*pitch)
	dstW := max(1, int(float64(d.srcW)*scale))
	dstH := max(1, int(float64(d.srcH)*scale))
	if d.lastScaled == nil || d.lastScaleW != dstW || d.lastScaleH != dstH {
		d.lastScaled = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		d.lastScaleW = dstW
		d.lastScaleH = dstH
	}
	scaleBGRAToRGBAInto(d.lastScaled, src, pitch, d.srcW, d.srcH, dstW, dstH)
	return d.lastScaled, nil
}

// scaleBGRAToRGBA converts BGRA rows in cached RAM to *image.RGBA, downscaling in a single pass when dst < src.
func scaleBGRAToRGBA(src []byte, srcPitch, srcW, srcH, dstW, dstH int) *image.RGBA {
	img := nextWinCapRGBA(dstW, dstH)
	scaleBGRAToRGBAInto(img, src, srcPitch, srcW, srcH, dstW, dstH)
	return img
}

func scaleBGRAToRGBAInto(img *image.RGBA, src []byte, srcPitch, srcW, srcH, dstW, dstH int) {
	if dstW == srcW && dstH == srcH {
		rowBytes := dstW * 4
		for y := 0; y < dstH; y++ {
			sRow := src[y*srcPitch : y*srcPitch+rowBytes]
			dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
			i := 0
			for ; i+8 <= rowBytes; i += 8 {
				v := binary.LittleEndian.Uint64(sRow[i:])
				rb := ((v & 0x000000FF000000FF) << 16) | ((v & 0x00FF000000FF0000) >> 16)
				binary.LittleEndian.PutUint64(dRow[i:], (v&0xFF00FF00FF00FF00)|rb|0xFF000000FF000000)
			}
			for ; i+4 <= rowBytes; i += 4 {
				dRow[i] = sRow[i+2]
				dRow[i+1] = sRow[i+1]
				dRow[i+2] = sRow[i]
				dRow[i+3] = 255
			}
		}
		return
	}

	// Fast single-pass fixed-point 16.16 downscaler in cached system RAM (<0.8 ms for 1080p -> 75%).
	stepX := (srcW << 16) / dstW
	stepY := (srcH << 16) / dstH
	for y := 0; y < dstH; y++ {
		sy := (y * stepY) >> 16
		sRow := src[sy*srcPitch:]
		dRow := img.Pix[y*img.Stride:]
		fx := 0
		for x := 0; x < dstW; x++ {
			si := (fx >> 16) * 4
			di := x * 4
			dRow[di+0] = sRow[si+2]
			dRow[di+1] = sRow[si+1]
			dRow[di+2] = sRow[si+0]
			dRow[di+3] = 255
			fx += stepX
		}
	}
}
