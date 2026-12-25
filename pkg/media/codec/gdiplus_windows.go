//go:build windows && amd64

package codec

import (
	"encoding/binary"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modGdiplus  = windows.NewLazySystemDLL("gdiplus.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGdiplusStartup             = modGdiplus.NewProc("GdiplusStartup")
	procGdipCreateBitmapFromScan0  = modGdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGdipCreateBitmapFromStream = modGdiplus.NewProc("GdipCreateBitmapFromStream")
	procGdipBitmapLockBits         = modGdiplus.NewProc("GdipBitmapLockBits")
	procGdipBitmapUnlockBits       = modGdiplus.NewProc("GdipBitmapUnlockBits")
	procGdipSaveImageToStream      = modGdiplus.NewProc("GdipSaveImageToStream")
	procGdipDisposeImage           = modGdiplus.NewProc("GdipDisposeImage")

	procCreateStreamOnHGlobal = modOle32.NewProc("CreateStreamOnHGlobal")
	procGetHGlobalFromStream  = modOle32.NewProc("GetHGlobalFromStream")
	procGlobalAlloc           = modKernel32.NewProc("GlobalAlloc")
	procGlobalFree            = modKernel32.NewProc("GlobalFree")
	procGlobalLock            = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock          = modKernel32.NewProc("GlobalUnlock")

	gdipOnce sync.Once
	gdipOK   bool
)

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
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

func swapRBAlpha255(dst []byte, dstStride int, src []byte, srcOff, srcStride, w, h int) {
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		sRow := src[srcOff+y*srcStride : srcOff+y*srcStride+rowBytes]
		dRow := dst[y*dstStride : y*dstStride+rowBytes]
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
