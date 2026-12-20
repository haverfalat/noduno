//go:build windows && amd64

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modGdiplus = windows.NewLazySystemDLL("gdiplus.dll")
	modOle32   = windows.NewLazySystemDLL("ole32.dll")

	procGdiplusStartup            = modGdiplus.NewProc("GdiplusStartup")
	procGdipCreateBitmapFromScan0 = modGdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGdipSaveImageToStream     = modGdiplus.NewProc("GdipSaveImageToStream")
	procGdipDisposeImage          = modGdiplus.NewProc("GdipDisposeImage")

	procCreateStreamOnHGlobal  = modOle32.NewProc("CreateStreamOnHGlobal")
	procGetHGlobalFromStream   = modOle32.NewProc("GetHGlobalFromStream")

	gdipOnce sync.Once
	gdipOK   bool

	// {557CF401-1A04-11D3-9A73-0000F81EF32E}
	clsidJPEGEncoder = windows.GUID{
		Data1: 0x557CF401, Data2: 0x1A04, Data3: 0x11D3,
		Data4: [8]byte{0x9A, 0x73, 0x00, 0x00, 0xF8, 0x1E, 0xF3, 0x2E},
	}
	// {1D5BE4B5-FA4A-452D-9CDD-5DB35105E7EB}
	guidEncoderQuality = windows.GUID{
		Data1: 0x1D5BE4B5, Data2: 0xFA4A, Data3: 0x452D,
		Data4: [8]byte{0x9C, 0xDD, 0x5D, 0xB3, 0x51, 0x05, 0xE7, 0xEB},
	}

	bgraScratchPool = sync.Pool{}
)

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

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

type iStreamVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	Read           uintptr
	Write          uintptr
	Seek           uintptr
}

type iStreamObj struct {
	vtbl *iStreamVtbl
}

func initGdiplus() bool {
	gdipOnce.Do(func() {
		if modGdiplus.Load() != nil || modOle32.Load() != nil {
			return
		}
		in := gdiplusStartupInput{GdiplusVersion: 1}
		var token uintptr
		st, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
		gdipOK = st == 0
	})
	return gdipOK
}

// swapRGBAToBGRA converts Go RGBA rows into contiguous GDI+ BGRA rows using 64-bit SWAR (2 pixels/op).
func swapRGBAToBGRA(dst []byte, src []byte, srcOff, srcStride, w, h int) {
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		sRow := src[srcOff+y*srcStride : srcOff+y*srcStride+rowBytes]
		dRow := dst[y*rowBytes : (y+1)*rowBytes]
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
}

// encodeFastJPEG uses native Windows GDI+ SIMD (SSE2/AVX2) JPEG compression without requiring CGO.
// Automatically falls back to Go's image/jpeg if GDI+ is unavailable or given a non-RGBA image.
func encodeFastJPEG(buf *bytes.Buffer, img image.Image, quality int) error {
	rgba, ok := img.(*image.RGBA)
	if ok && initGdiplus() {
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
			swapRGBAToBGRA(bgra, rgba.Pix, startOff, rgba.Stride, w, h)

			const pixelFormat32bppRGB = 0x00022009
			var gpBmp uintptr
			st, _, _ := procGdipCreateBitmapFromScan0.Call(
				uintptr(w), uintptr(h), uintptr(w*4),
				pixelFormat32bppRGB,
				uintptr(unsafe.Pointer(&bgra[0])),
				uintptr(unsafe.Pointer(&gpBmp)),
			)
			if st == 0 && gpBmp != 0 {
				var stream uintptr
				hr, _, _ := procCreateStreamOnHGlobal.Call(0, 1, uintptr(unsafe.Pointer(&stream)))
				if hr == 0 && stream != 0 {
					qVal := new(uint32)
					*qVal = uint32(max(1, min(100, quality)))
					var params gpEncoderParameters
					params.Count = 1
					params.Parameter[0] = gpEncoderParameter{
						Guid:           guidEncoderQuality,
						NumberOfValues: 1,
						Type:           4, // EncoderParameterValueTypeLong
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
					bgraScratchPool.Put(bgra)

					stObj := (*iStreamObj)(unsafe.Pointer(stream))
					defer syscall.SyscallN(stObj.vtbl.Release, stream)

					if saveSt == 0 {
						var endPos uint64
						// STREAM_SEEK_END = 2
						seekHR, _, _ := syscall.SyscallN(stObj.vtbl.Seek, stream, 0, 2, uintptr(unsafe.Pointer(&endPos)))
						var hGlobal uintptr
						hgHR, _, _ := procGetHGlobalFromStream.Call(stream, uintptr(unsafe.Pointer(&hGlobal)))
						if seekHR == 0 && hgHR == 0 && hGlobal != 0 && endPos > 2 && endPos <= 32<<20 {
							ptr, _, _ := procGlobalLock.Call(hGlobal)
							if ptr != 0 {
								encoded := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(endPos))
								valid := encoded[0] == 0xFF && encoded[1] == 0xD8
								if valid {
									buf.Write(encoded)
								}
								procGlobalUnlock.Call(hGlobal)
								if valid {
									return nil
								}
							}
						}
					}
					return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
				}
				procGdipDisposeImage.Call(gpBmp)
			}
			bgraScratchPool.Put(bgra)
		}
	}
	return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
}
