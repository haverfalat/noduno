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

func decodeJPEGWithGdiplus(data []byte, w, h int, copyFn func(src []byte, srcStride int)) bool {
	if len(data) <= 2 || w <= 0 || h <= 0 || !initGdiplus() {
		return false
	}
	const gmemMoveable = 0x0002
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data)), data)
	procGlobalUnlock.Call(hMem)

	var stream uintptr
	hr, _, _ := procCreateStreamOnHGlobal.Call(hMem, 1, uintptr(unsafe.Pointer(&stream)))
	if hr != 0 || stream == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	stObj := (*iStreamObj)(unsafe.Pointer(stream))
	defer syscall.SyscallN(stObj.vtbl.Release, stream)

	var gpBmp uintptr
	st, _, _ := procGdipCreateBitmapFromStream.Call(stream, uintptr(unsafe.Pointer(&gpBmp)))
	if st != 0 || gpBmp == 0 {
		return false
	}
	defer procGdipDisposeImage.Call(gpBmp)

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
	if lockSt != 0 {
		return false
	}
	defer procGdipBitmapUnlockBits.Call(gpBmp, uintptr(unsafe.Pointer(&bd)))

	if int(bd.Width) != w || int(bd.Height) != h || bd.Stride <= 0 || bd.Scan0 == 0 {
		return false
	}
	srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(bd.Scan0)), h*int(bd.Stride))
	copyFn(srcBytes, int(bd.Stride))
	return true
}

func DecodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if len(dst.Pix) >= h*dst.Stride && decodeJPEGWithGdiplus(data, w, h, func(src []byte, srcStride int) {
		SwapRBAlpha255(dst.Pix, dst.Stride, src, 0, srcStride, w, h)
	}) {
		return nil
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	draw.Draw(dst, b, img, img.Bounds().Min, draw.Src)
	return nil
}

func DecodeJPEGIntoBGRA(data []byte, dst []byte, stride, w, h int) error {
	rowBytes := w * 4
	if stride >= rowBytes && len(dst) >= (h-1)*stride+rowBytes && decodeJPEGWithGdiplus(data, w, h, func(src []byte, srcStride int) {
		if stride == rowBytes && srcStride == rowBytes {
			copy(dst[:h*rowBytes], src[:h*rowBytes])
			return
		}
		for y := 0; y < h; y++ {
			copy(dst[y*stride:y*stride+rowBytes], src[y*srcStride:y*srcStride+rowBytes])
		}
	}) {
		return nil
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := DecodeJPEGIntoRGBA(data, rgba); err != nil {
		return err
	}
	SwapRBAlpha255(dst, stride, rgba.Pix, 0, rgba.Stride, w, h)
	return nil
}
