//go:build windows && amd64

package camera

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modOle32       = windows.NewLazySystemDLL("ole32.dll")
	modMFPlat      = windows.NewLazySystemDLL("mfplat.dll")
	modMF          = windows.NewLazySystemDLL("mf.dll")
	modMFReadWrite = windows.NewLazySystemDLL("mfreadwrite.dll")

	procCoInitializeEx                      = modOle32.NewProc("CoInitializeEx")
	procCoTaskMemFree                       = modOle32.NewProc("CoTaskMemFree")
	procMFStartup                           = modMFPlat.NewProc("MFStartup")
	procMFCreateAttributes                  = modMFPlat.NewProc("MFCreateAttributes")
	procMFCreateMediaType                   = modMFPlat.NewProc("MFCreateMediaType")
	procMFEnumDeviceSources                 = modMF.NewProc("MFEnumDeviceSources")
	procMFCreateSourceReaderFromMediaSource = modMFReadWrite.NewProc("MFCreateSourceReaderFromMediaSource")

	mfInitOnce sync.Once
	mfInitOK   bool

	iidIMFMediaSource = windows.GUID{
		Data1: 0x279A808D, Data2: 0xAEC7, Data3: 0x40C8,
		Data4: [8]byte{0x9C, 0x6B, 0xA6, 0xB4, 0x92, 0xC7, 0x8A, 0x66},
	}

	mfDevSourceAttrSourceType = windows.GUID{
		Data1: 0xC60AC5FE, Data2: 0x252A, Data3: 0x478F,
		Data4: [8]byte{0xA0, 0xEF, 0xBC, 0x8F, 0xA5, 0xF7, 0xCA, 0xD3},
	}

	mfDevSourceAttrVidcapGUID = windows.GUID{
		Data1: 0x8AC3587A, Data2: 0x4AE7, Data3: 0x42D8,
		Data4: [8]byte{0x99, 0xE0, 0x0A, 0x60, 0x13, 0xEE, 0xF9, 0x0F},
	}

	mfSourceReaderEnableVideoProcessing = windows.GUID{
		Data1: 0xFB394F3D, Data2: 0xCCF1, Data3: 0x42EE,
		Data4: [8]byte{0xBB, 0xB3, 0xF9, 0xB8, 0x45, 0xD5, 0x68, 0x1D},
	}

	mfMTMajorType = windows.GUID{
		Data1: 0x48EBA18E, Data2: 0xF8C9, Data3: 0x4687,
		Data4: [8]byte{0xBF, 0x11, 0x0A, 0x74, 0xC9, 0xF9, 0x6A, 0x8F},
	}

	mfMediaTypeVideo = windows.GUID{
		Data1: 0x73646976, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}

	mfMTSubtype = windows.GUID{
		Data1: 0xF7E34C9A, Data2: 0x42E8, Data3: 0x4714,
		Data4: [8]byte{0xB7, 0x4B, 0xCB, 0x29, 0xD7, 0x2C, 0x35, 0xE5},
	}

	mfVideoFormatMJPG = windows.GUID{
		Data1: 0x47504A4D, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}

	mfVideoFormatRGB32 = windows.GUID{
		Data1: 22, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}

	mfVideoFormatARGB32 = windows.GUID{
		Data1: 21, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}

	mfMTFrameSize = windows.GUID{
		Data1: 0x1652C33D, Data2: 0xD6B2, Data3: 0x4012,
		Data4: [8]byte{0xB8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xA3, 0x7D},
	}

	mfMTDefaultStride = windows.GUID{
		Data1: 0x644B4E48, Data2: 0x1E02, Data3: 0x4516,
		Data4: [8]byte{0xB0, 0xEB, 0xC0, 0x1C, 0xA9, 0xD4, 0x9A, 0xC6},
	}
)

const (
	mfVersion                  = 0x00020070
	mfFirstVideoStream         = 0xFFFFFFFC
	mfSourceReaderFError       = 0x1
	mfSourceReaderFEndOfStream = 0x2
	mfSourceReaderFTypeChanged = 0x20
)

func ensureMF() bool {
	mfInitOnce.Do(func() {
		if modMFPlat.Load() != nil || modMF.Load() != nil || modMFReadWrite.Load() != nil || modOle32.Load() != nil {
			return
		}
		hr, _, _ := procMFStartup.Call(mfVersion, 0)
		mfInitOK = uint32(hr) == 0
	})
	return mfInitOK
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func readMFMediaFormat(reader uintptr) (w, h, stride int, isMJPG bool, ok bool) {
	var curMT uintptr

	hr, _, _ := syscall.SyscallN(comVtbl(reader, 6), reader, mfFirstVideoStream, uintptr(unsafe.Pointer(&curMT)))
	if uint32(hr) != 0 || curMT == 0 {
		return 0, 0, 0, false, false
	}
	defer comRelease(&curMT)

	var packedSize uint64

	shr, _, _ := syscall.SyscallN(comVtbl(curMT, 8), curMT, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&packedSize)))
	if uint32(shr) != 0 {
		return 0, 0, 0, false, false
	}
	w = int(uint32(packedSize >> 32))
	h = int(uint32(packedSize))
	if w <= 0 || h <= 0 {
		return 0, 0, 0, false, false
	}

	var sub windows.GUID

	ghr, _, _ := syscall.SyscallN(comVtbl(curMT, 10), curMT, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
	if uint32(ghr) != 0 {
		return 0, 0, 0, false, false
	}
	isMJPG = sub == mfVideoFormatMJPG
	if !isMJPG && sub != mfVideoFormatRGB32 && sub != mfVideoFormatARGB32 {
		return 0, 0, 0, false, false
	}

	var rawStride uint32

	stHR, _, _ := syscall.SyscallN(comVtbl(curMT, 7), curMT, uintptr(unsafe.Pointer(&mfMTDefaultStride)), uintptr(unsafe.Pointer(&rawStride)))
	if uint32(stHR) == 0 && rawStride != 0 {
		stride = int(int32(rawStride))
	} else {
		stride = w * 4
	}
	return w, h, stride, isMJPG, true
}
