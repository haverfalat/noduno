//go:build windows && amd64

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/jpeg"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	admGdiplus  = windows.NewLazySystemDLL("gdiplus.dll")
	admOle32    = windows.NewLazySystemDLL("ole32.dll")
	admKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procAdmGdiplusStartup             = admGdiplus.NewProc("GdiplusStartup")
	procAdmGdipCreateBitmapFromStream = admGdiplus.NewProc("GdipCreateBitmapFromStream")
	procAdmGdipBitmapLockBits         = admGdiplus.NewProc("GdipBitmapLockBits")
	procAdmGdipBitmapUnlockBits       = admGdiplus.NewProc("GdipBitmapUnlockBits")
	procAdmGdipDisposeImage           = admGdiplus.NewProc("GdipDisposeImage")

	procAdmCreateStreamOnHGlobal = admOle32.NewProc("CreateStreamOnHGlobal")
	procAdmGlobalAlloc           = admKernel32.NewProc("GlobalAlloc")
	procAdmGlobalFree            = admKernel32.NewProc("GlobalFree")
	procAdmGlobalLock            = admKernel32.NewProc("GlobalLock")
	procAdmGlobalUnlock          = admKernel32.NewProc("GlobalUnlock")

	admGdipOnce sync.Once
	admGdipOK   bool
)

type admGdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

type admGpRect struct {
	X, Y, Width, Height int32
}

type admBitmapData struct {
	Width       uint32
	Height      uint32
	Stride      int32
	PixelFormat int32
	Scan0       uintptr
	Reserved    uintptr
}

type admIStreamVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

type admIStreamObj struct {
	vtbl *admIStreamVtbl
}

func initAdminGdiplus() bool {
	admGdipOnce.Do(func() {
		if admGdiplus.Load() != nil || admOle32.Load() != nil {
			return
		}
		in := admGdiplusStartupInput{GdiplusVersion: 1}
		var token uintptr
		st, _, _ := procAdmGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
		admGdipOK = st == 0
	})
	return admGdipOK
}

// decodeJPEGIntoRGBA decodes JPEG bytes directly into dst using native Windows GDI+ SIMD decoding.
// Falls back to Go's image/jpeg on any error.
func decodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if len(data) > 2 && w > 0 && h > 0 && len(dst.Pix) >= h*dst.Stride && initAdminGdiplus() {
		const gmemMoveable = 0x0002
		hMem, _, _ := procAdmGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
		if hMem != 0 {
			ptr, _, _ := procAdmGlobalLock.Call(hMem)
			if ptr != 0 {
				copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data)), data)
				procAdmGlobalUnlock.Call(hMem)
				var stream uintptr
				hr, _, _ := procAdmCreateStreamOnHGlobal.Call(hMem, 1, uintptr(unsafe.Pointer(&stream)))
				if hr == 0 && stream != 0 {
					stObj := (*admIStreamObj)(unsafe.Pointer(stream))
					var gpBmp uintptr
					st, _, _ := procAdmGdipCreateBitmapFromStream.Call(stream, uintptr(unsafe.Pointer(&gpBmp)))
					if st == 0 && gpBmp != 0 {
						rect := admGpRect{X: 0, Y: 0, Width: int32(w), Height: int32(h)}
						var bd admBitmapData
						const (
							imageLockModeRead    = 0x0001
							pixelFormat32bppARGB = 0x0026200A
						)
						lockSt, _, _ := procAdmGdipBitmapLockBits.Call(
							gpBmp,
							uintptr(unsafe.Pointer(&rect)),
							imageLockModeRead,
							pixelFormat32bppARGB,
							uintptr(unsafe.Pointer(&bd)),
						)
						ok := false
						if lockSt == 0 && int(bd.Width) == w && int(bd.Height) == h && bd.Stride > 0 && bd.Scan0 != 0 {
							srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(bd.Scan0)), h*int(bd.Stride))
							rowBytes := w * 4
							for y := 0; y < h; y++ {
								sRow := srcBytes[y*int(bd.Stride) : y*int(bd.Stride)+rowBytes]
								dRow := dst.Pix[y*dst.Stride : y*dst.Stride+rowBytes]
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
							ok = true
						}
						if lockSt == 0 {
							procAdmGdipBitmapUnlockBits.Call(gpBmp, uintptr(unsafe.Pointer(&bd)))
						}
						procAdmGdipDisposeImage.Call(gpBmp)
						syscall.SyscallN(stObj.vtbl.Release, stream)
						if ok {
							return nil
						}
					} else {
						syscall.SyscallN(stObj.vtbl.Release, stream)
					}
				} else {
					procAdmGlobalFree.Call(hMem)
				}
			} else {
				procAdmGlobalFree.Call(hMem)
			}
		}
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	draw.Draw(dst, b, img, img.Bounds().Min, draw.Src)
	return nil
}
