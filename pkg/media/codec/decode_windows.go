//go:build windows && amd64

package codec

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"syscall"
	"unsafe"
)

type gpRect struct {
	X, Y, Width, Height int32
}

type gpBitmapData struct {
	Width       uint32
	Height      uint32
	Stride      int32
	PixelFormat int32
	Scan0       uintptr
	Reserved    uintptr
}

func DecodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if len(data) > 2 && w > 0 && h > 0 && len(dst.Pix) >= h*dst.Stride && initGdiplus() {
		const gmemMoveable = 0x0002
		hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
		if hMem != 0 {
			ptr, _, _ := procGlobalLock.Call(hMem)
			if ptr != 0 {
				copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data)), data)
				procGlobalUnlock.Call(hMem)
				var stream uintptr
				hr, _, _ := procCreateStreamOnHGlobal.Call(hMem, 1, uintptr(unsafe.Pointer(&stream)))
				if hr == 0 && stream != 0 {
					stObj := (*iStreamObj)(unsafe.Pointer(stream))
					var gpBmp uintptr
					st, _, _ := procGdipCreateBitmapFromStream.Call(stream, uintptr(unsafe.Pointer(&gpBmp)))
					if st == 0 && gpBmp != 0 {
						rect := gpRect{X: 0, Y: 0, Width: int32(w), Height: int32(h)}
						var bd gpBitmapData
						const (
							imageLockModeRead    = 0x0001
							pixelFormat32bppARGB = 0x0026200A
						)
						lockSt, _, _ := procGdipBitmapLockBits.Call(
							gpBmp,
							uintptr(unsafe.Pointer(&rect)),
							imageLockModeRead,
							pixelFormat32bppARGB,
							uintptr(unsafe.Pointer(&bd)),
						)
						ok := false
						if lockSt == 0 && int(bd.Width) == w && int(bd.Height) == h && bd.Stride > 0 && bd.Scan0 != 0 {
							srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(bd.Scan0)), h*int(bd.Stride))
							swapRBAlpha255(dst.Pix, dst.Stride, srcBytes, 0, int(bd.Stride), w, h)
							ok = true
						}
						if lockSt == 0 {
							procGdipBitmapUnlockBits.Call(gpBmp, uintptr(unsafe.Pointer(&bd)))
						}
						procGdipDisposeImage.Call(gpBmp)
						syscall.SyscallN(stObj.vtbl.Release, stream)
						if ok {
							return nil
						}
					} else {
						syscall.SyscallN(stObj.vtbl.Release, stream)
					}
				} else {
					procGlobalFree.Call(hMem)
				}
			} else {
				procGlobalFree.Call(hMem)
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
