//go:build windows && amd64

package codec

import (
	"bytes"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidJPEGEncoder = windows.GUID{
		Data1: 0x557CF401, Data2: 0x1A04, Data3: 0x11D3,
		Data4: [8]byte{0x9A, 0x73, 0x00, 0x00, 0xF8, 0x1E, 0xF3, 0x2E},
	}

	guidEncoderQuality = windows.GUID{
		Data1: 0x1D5BE4B5, Data2: 0xFA4A, Data3: 0x452D,
		Data4: [8]byte{0x9C, 0xDD, 0x5D, 0xB3, 0x51, 0x05, 0xE7, 0xEB},
	}

	bgraScratchPool = sync.Pool{}
)

type gpEncoderParameter struct {
	Guid           windows.GUID
	NumberOfValues uint32
	Type           uint32
	Value          *uint32
}

type gpEncoderParameters struct {
	Count     uint32
	Parameter [1]gpEncoderParameter
}

func encodeBGRAWithGdiplus(buf *bytes.Buffer, bgra []byte, stride, w, h, quality int) bool {
	if !initGdiplus() || w <= 0 || h <= 0 || stride < w*4 || len(bgra) < (h-1)*stride+w*4 {
		return false
	}
	const pixelFormat32bppRGB = 0x00022009
	var gpBmp uintptr
	st, _, _ := procGdipCreateBitmapFromScan0.Call(
		uintptr(w), uintptr(h), uintptr(stride),
		pixelFormat32bppRGB,
		uintptr(unsafe.Pointer(&bgra[0])),
		uintptr(unsafe.Pointer(&gpBmp)),
	)
	if st != 0 || gpBmp == 0 {
		return false
	}
	var stream uintptr
	hr, _, _ := procCreateStreamOnHGlobal.Call(0, 1, uintptr(unsafe.Pointer(&stream)))
	if hr != 0 || stream == 0 {
		procGdipDisposeImage.Call(gpBmp)
		return false
	}
	qVal := new(uint32)
	*qVal = uint32(max(1, min(100, quality)))
	var params gpEncoderParameters
	params.Count = 1
	params.Parameter[0] = gpEncoderParameter{
		Guid:           guidEncoderQuality,
		NumberOfValues: 1,
		Type:           4,
		Value:          qVal,
	}
	saveSt, _, _ := procGdipSaveImageToStream.Call(
		gpBmp, stream,
		uintptr(unsafe.Pointer(&clsidJPEGEncoder)),
		uintptr(unsafe.Pointer(&params)),
	)
	runtime.KeepAlive(&params)
	runtime.KeepAlive(&qVal)
	runtime.KeepAlive(bgra)
	procGdipDisposeImage.Call(gpBmp)

	stObj := (*iStreamObj)(unsafe.Pointer(stream))
	defer syscall.SyscallN(stObj.vtbl.Release, stream)

	if saveSt != 0 {
		return false
	}
	var endPos uint64
	seekHR, _, _ := syscall.SyscallN(stObj.vtbl.Seek, stream, 0, 2, uintptr(unsafe.Pointer(&endPos)))
	var hGlobal uintptr
	hgHR, _, _ := procGetHGlobalFromStream.Call(stream, uintptr(unsafe.Pointer(&hGlobal)))
	if seekHR != 0 || hgHR != 0 || hGlobal == 0 || endPos <= 2 || endPos > 32<<20 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hGlobal)
	if ptr == 0 {
		return false
	}
	encoded := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(endPos))
	valid := encoded[0] == 0xFF && encoded[1] == 0xD8
	if valid {
		buf.Write(encoded)
	}
	procGlobalUnlock.Call(hGlobal)
	return valid
}

func EncodeBGRAJPEG(buf *bytes.Buffer, bgra []byte, stride, w, h, quality int) error {
	if encodeBGRAWithGdiplus(buf, bgra, stride, w, h, quality) {
		return nil
	}
	need := w * h * 4
	var rgba []byte
	if v := bgraScratchPool.Get(); v != nil {
		if s := v.([]byte); cap(s) >= need {
			rgba = s[:need]
		}
	}
	if rgba == nil {
		rgba = make([]byte, need)
	}
	defer bgraScratchPool.Put(rgba)
	SwapRBAlpha255(rgba, w*4, bgra, 0, stride, w, h)
	return jpeg.Encode(buf, &image.RGBA{Pix: rgba, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, &jpeg.Options{Quality: quality})
}

func EncodeJPEG(buf *bytes.Buffer, img image.Image, quality int) error {
	if rgba, ok := img.(*image.RGBA); ok && initGdiplus() {
		b := rgba.Bounds()
		w, h := b.Dx(), b.Dy()
		startOff := rgba.PixOffset(b.Min.X, b.Min.Y)
		if w > 0 && h > 0 && startOff >= 0 && startOff+(h-1)*rgba.Stride+w*4 <= len(rgba.Pix) {
			need := w * h * 4
			var bgra []byte
			if v := bgraScratchPool.Get(); v != nil {
				if s := v.([]byte); cap(s) >= need {
					bgra = s[:need]
				}
			}
			if bgra == nil {
				bgra = make([]byte, need)
			}
			SwapRBAlpha255(bgra, w*4, rgba.Pix, startOff, rgba.Stride, w, h)
			ok := encodeBGRAWithGdiplus(buf, bgra, w*4, w, h, quality)
			bgraScratchPool.Put(bgra)
			if ok {
				return nil
			}
		}
	}
	return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
}
