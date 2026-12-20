//go:build windows && amd64

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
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

	// {279A808D-AEC7-40C8-9C6B-A6B492C78A66}
	iidIMFMediaSource = windows.GUID{
		Data1: 0x279A808D, Data2: 0xAEC7, Data3: 0x40C8,
		Data4: [8]byte{0x9C, 0x6B, 0xA6, 0xB4, 0x92, 0xC7, 0x8A, 0x66},
	}
	// {C60AC5FE-252A-478F-A0EF-BC8FA5F7CAD3}
	mfDevSourceAttrSourceType = windows.GUID{
		Data1: 0xC60AC5FE, Data2: 0x252A, Data3: 0x478F,
		Data4: [8]byte{0xA0, 0xEF, 0xBC, 0x8F, 0xA5, 0xF7, 0xCA, 0xD3},
	}
	// {8AC3587A-4AE7-42D8-99E0-0A6013EEF90F}
	mfDevSourceAttrVidcapGUID = windows.GUID{
		Data1: 0x8AC3587A, Data2: 0x4AE7, Data3: 0x42D8,
		Data4: [8]byte{0x99, 0xE0, 0x0A, 0x60, 0x13, 0xEE, 0xF9, 0x0F},
	}
	// {FB394F3D-CCF1-42EE-BBB3-F9B845D5681D}
	mfSourceReaderEnableVideoProcessing = windows.GUID{
		Data1: 0xFB394F3D, Data2: 0xCCF1, Data3: 0x42EE,
		Data4: [8]byte{0xBB, 0xB3, 0xF9, 0xB8, 0x45, 0xD5, 0x68, 0x1D},
	}
	// {48EBA18E-F8C9-4687-BF11-0A74C9F96A8F}
	mfMTMajorType = windows.GUID{
		Data1: 0x48EBA18E, Data2: 0xF8C9, Data3: 0x4687,
		Data4: [8]byte{0xBF, 0x11, 0x0A, 0x74, 0xC9, 0xF9, 0x6A, 0x8F},
	}
	// {73646976-0000-0010-8000-00AA00389B71}
	mfMediaTypeVideo = windows.GUID{
		Data1: 0x73646976, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	// {F7E34C9A-42E8-4714-B74B-CB29D72C35E5}
	mfMTSubtype = windows.GUID{
		Data1: 0xF7E34C9A, Data2: 0x42E8, Data3: 0x4714,
		Data4: [8]byte{0xB7, 0x4B, 0xCB, 0x29, 0xD7, 0x2C, 0x35, 0xE5},
	}
	// FCC('MJPG') = 0x47504A4D
	mfVideoFormatMJPG = windows.GUID{
		Data1: 0x47504A4D, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	// D3DFMT_X8R8G8B8 = 22
	mfVideoFormatRGB32 = windows.GUID{
		Data1: 22, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	// D3DFMT_A8R8G8B8 = 21
	mfVideoFormatARGB32 = windows.GUID{
		Data1: 21, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	// {1652C33D-D6B2-4012-B834-72030849A37D}
	mfMTFrameSize = windows.GUID{
		Data1: 0x1652C33D, Data2: 0xD6B2, Data3: 0x4012,
		Data4: [8]byte{0xB8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xA3, 0x7D},
	}
	// {644B4E48-1E02-4516-B0EB-C01CA9D49AC6}
	mfMTDefaultStride = windows.GUID{
		Data1: 0x644B4E48, Data2: 0x1E02, Data3: 0x4516,
		Data4: [8]byte{0xB0, 0xEB, 0xC0, 0x1C, 0xA9, 0xD4, 0x9A, 0xC6},
	}
)

const (
	mfVersion                   = 0x00020070
	mfFirstVideoStream          = 0xFFFFFFFC
	mfSourceReaderFError        = 0x1
	mfSourceReaderFEndOfStream  = 0x2
	mfSourceReaderFTypeChanged  = 0x20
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
	// IMFSourceReader::GetCurrentMediaType = slot 6
	hr, _, _ := syscall.SyscallN(comVtbl(reader, 6), reader, mfFirstVideoStream, uintptr(unsafe.Pointer(&curMT)))
	if uint32(hr) != 0 || curMT == 0 {
		return 0, 0, 0, false, false
	}
	defer comRelease(&curMT)

	var packedSize uint64
	// IMFAttributes::GetUINT64 = slot 8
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
	// IMFAttributes::GetGUID = slot 10
	ghr, _, _ := syscall.SyscallN(comVtbl(curMT, 10), curMT, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
	if uint32(ghr) != 0 {
		return 0, 0, 0, false, false
	}
	isMJPG = sub == mfVideoFormatMJPG
	if !isMJPG && sub != mfVideoFormatRGB32 && sub != mfVideoFormatARGB32 {
		return 0, 0, 0, false, false
	}

	var rawStride uint32
	// IMFAttributes::GetUINT32 = slot 7
	stHR, _, _ := syscall.SyscallN(comVtbl(curMT, 7), curMT, uintptr(unsafe.Pointer(&mfMTDefaultStride)), uintptr(unsafe.Pointer(&rawStride)))
	if uint32(stHR) == 0 && rawStride != 0 {
		stride = int(int32(rawStride))
	} else {
		stride = w * 4
	}
	return w, h, stride, isMJPG, true
}

// streamCameraMF opens a Windows 10/11 webcam ONCE via Media Foundation IMFSourceReader
// (steady camera LED, zero flashing, zero PowerShell spawning) and streams continuous 30 FPS frames.
func streamCameraMF(camIdx, reqW, reqH int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, jpg []byte) bool) error {
	if !ensureMF() {
		return fmt.Errorf("Windows Media Foundation unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED

	if reqW <= 0 || reqH <= 0 {
		reqW, reqH = 1280, 720
	}

	var devAttrs uintptr
	if hr, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&devAttrs)), 1); uint32(hr) != 0 || devAttrs == 0 {
		return fmt.Errorf("MFCreateAttributes failed")
	}
	defer comRelease(&devAttrs)

	// IMFAttributes::SetGUID = slot 24
	syscall.SyscallN(comVtbl(devAttrs, 24), devAttrs, uintptr(unsafe.Pointer(&mfDevSourceAttrSourceType)), uintptr(unsafe.Pointer(&mfDevSourceAttrVidcapGUID)))

	var devicesPtr uintptr
	var count uint32
	if hr, _, _ := procMFEnumDeviceSources.Call(devAttrs, uintptr(unsafe.Pointer(&devicesPtr)), uintptr(unsafe.Pointer(&count))); uint32(hr) != 0 || count == 0 || devicesPtr == 0 {
		return fmt.Errorf("no Windows Media Foundation camera devices found")
	}
	activates := unsafe.Slice((*uintptr)(unsafe.Pointer(devicesPtr)), int(count))
	chosenIdx := camIdx
	if chosenIdx < 0 || chosenIdx >= int(count) {
		chosenIdx = 0
	}
	chosenAct := activates[chosenIdx]
	for i := range activates {
		if i != chosenIdx && activates[i] != 0 {
			tmp := activates[i]
			comRelease(&tmp)
		}
	}
	procCoTaskMemFree.Call(devicesPtr)
	defer func() {
		if chosenAct != 0 {
			// IMFActivate::ShutdownObject = slot 34
			syscall.SyscallN(comVtbl(chosenAct, 34), chosenAct)
			comRelease(&chosenAct)
		}
	}()

	var mediaSrc uintptr
	// IMFActivate::ActivateObject = slot 33
	if hr, _, _ := syscall.SyscallN(comVtbl(chosenAct, 33), chosenAct, uintptr(unsafe.Pointer(&iidIMFMediaSource)), uintptr(unsafe.Pointer(&mediaSrc))); uint32(hr) != 0 || mediaSrc == 0 {
		return fmt.Errorf("camera ActivateObject failed (camera may be in use): 0x%x", uint32(hr))
	}
	defer func() {
		if mediaSrc != 0 {
			// IMFMediaSource::Shutdown = slot 12
			syscall.SyscallN(comVtbl(mediaSrc, 12), mediaSrc)
			comRelease(&mediaSrc)
		}
	}()

	var rdrAttrs uintptr
	if hr, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&rdrAttrs)), 1); uint32(hr) == 0 && rdrAttrs != 0 {
		// IMFAttributes::SetUINT32 = slot 21
		syscall.SyscallN(comVtbl(rdrAttrs, 21), rdrAttrs, uintptr(unsafe.Pointer(&mfSourceReaderEnableVideoProcessing)), 1)
		defer comRelease(&rdrAttrs)
	}

	var reader uintptr
	if hr, _, _ := procMFCreateSourceReaderFromMediaSource.Call(mediaSrc, rdrAttrs, uintptr(unsafe.Pointer(&reader))); uint32(hr) != 0 || reader == 0 {
		return fmt.Errorf("MFCreateSourceReaderFromMediaSource failed: 0x%x", uint32(hr))
	}
	defer comRelease(&reader)

	// Scan native camera modes to pick the closest match to (reqW, reqH), strongly preferring
	// hardware MJPG (zero CPU JPEG encoding, 30 FPS direct USB passthrough!).
	var bestMJPG, bestAny uintptr
	bestMJPGScore, bestAnyScore := int(^uint(0)>>1), int(^uint(0)>>1)
	for idx := uint32(0); idx < 128; idx++ {
		var mt uintptr
		// IMFSourceReader::GetNativeMediaType = slot 5
		hr, _, _ := syscall.SyscallN(comVtbl(reader, 5), reader, mfFirstVideoStream, uintptr(idx), uintptr(unsafe.Pointer(&mt)))
		if uint32(hr) != 0 || mt == 0 {
			break
		}
		var packed uint64
		shr, _, _ := syscall.SyscallN(comVtbl(mt, 8), mt, uintptr(unsafe.Pointer(&mfMTFrameSize)), uintptr(unsafe.Pointer(&packed)))
		var sub windows.GUID
		ghr, _, _ := syscall.SyscallN(comVtbl(mt, 10), mt, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
		if uint32(shr) == 0 && uint32(ghr) == 0 {
			mw, mh := int(uint32(packed>>32)), int(uint32(packed))
			if mw > 0 && mh > 0 {
				score := absInt(mw-reqW) + absInt(mh-reqH)
				if sub == mfVideoFormatMJPG && score < bestMJPGScore {
					comRelease(&bestMJPG)
					bestMJPG = mt
					bestMJPGScore = score
					continue
				} else if score < bestAnyScore {
					comRelease(&bestAny)
					bestAny = mt
					bestAnyScore = score
					continue
				}
			}
		}
		comRelease(&mt)
	}

	configured := false
	if bestMJPG != 0 && bestMJPGScore <= bestAnyScore+640 {
		// IMFSourceReader::SetCurrentMediaType = slot 7
		hr, _, _ := syscall.SyscallN(comVtbl(reader, 7), reader, mfFirstVideoStream, 0, bestMJPG)
		if uint32(hr) == 0 {
			configured = true
		}
	}
	comRelease(&bestMJPG)

	if !configured {
		if bestAny != 0 {
			syscall.SyscallN(comVtbl(reader, 7), reader, mfFirstVideoStream, 0, bestAny)
		}
		// Request RGB32 output via Media Foundation's built-in SIMD color converter.
		var outMT uintptr
		if hr, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&outMT))); uint32(hr) == 0 && outMT != 0 {
			syscall.SyscallN(comVtbl(outMT, 24), outMT, uintptr(unsafe.Pointer(&mfMTMajorType)), uintptr(unsafe.Pointer(&mfMediaTypeVideo)))
			syscall.SyscallN(comVtbl(outMT, 24), outMT, uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&mfVideoFormatRGB32)))
			syscall.SyscallN(comVtbl(reader, 7), reader, mfFirstVideoStream, 0, outMT)
			comRelease(&outMT)
		}
	}
	comRelease(&bestAny)

	w, h, stride, isMJPG, ok := readMFMediaFormat(reader)
	if !ok {
		return fmt.Errorf("unsupported Media Foundation camera output format")
	}

	var rgbaBuf *image.RGBA
	var jpegOut bytes.Buffer

	for {
		select {
		case <-stop:
			return nil
		default:
		}

		var actualStream, flags uint32
		var ts int64
		var sample uintptr
		// IMFSourceReader::ReadSample = slot 9
		hr, _, _ := syscall.SyscallN(
			comVtbl(reader, 9),
			reader,
			mfFirstVideoStream,
			0,
			uintptr(unsafe.Pointer(&actualStream)),
			uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&ts)),
			uintptr(unsafe.Pointer(&sample)),
		)
		if uint32(hr) != 0 {
			comRelease(&sample)
			return fmt.Errorf("IMFSourceReader ReadSample failed: 0x%x", uint32(hr))
		}
		if flags&(mfSourceReaderFError|mfSourceReaderFEndOfStream) != 0 {
			comRelease(&sample)
			return fmt.Errorf("camera stream ended (flags=0x%x)", flags)
		}
		if flags&mfSourceReaderFTypeChanged != 0 {
			if nw, nh, nst, nmj, nok := readMFMediaFormat(reader); nok {
				w, h, stride, isMJPG = nw, nh, nst, nmj
			}
		}
		if sample == 0 {
			continue
		}

		var mediaBuf uintptr
		// IMFSample::ConvertToContiguousBuffer = slot 41
		bhr, _, _ := syscall.SyscallN(comVtbl(sample, 41), sample, uintptr(unsafe.Pointer(&mediaBuf)))
		comRelease(&sample)
		if uint32(bhr) != 0 || mediaBuf == 0 {
			continue
		}

		var pData uintptr
		var maxLen, curLen uint32
		// IMFMediaBuffer::Lock = slot 3
		lhr, _, _ := syscall.SyscallN(
			comVtbl(mediaBuf, 3),
			mediaBuf,
			uintptr(unsafe.Pointer(&pData)),
			uintptr(unsafe.Pointer(&maxLen)),
			uintptr(unsafe.Pointer(&curLen)),
		)
		if uint32(lhr) != 0 || pData == 0 || curLen == 0 {
			comRelease(&mediaBuf)
			continue
		}

		raw := unsafe.Slice((*byte)(unsafe.Pointer(pData)), int(curLen))
		var jpgBytes []byte
		if isMJPG {
			// Hardware MJPEG passthrough: verify SOI marker and copy directly (0ms CPU encode!).
			if len(raw) > 4 && raw[0] == 0xFF && raw[1] == 0xD8 {
				jpgBytes = make([]byte, len(raw))
				copy(jpgBytes, raw)
			}
		} else {
			absStride := absInt(stride)
			if absStride >= w*4 && len(raw) >= absStride*h {
				if rgbaBuf == nil || rgbaBuf.Rect.Dx() != w || rgbaBuf.Rect.Dy() != h {
					rgbaBuf = image.NewRGBA(image.Rect(0, 0, w, h))
				}
				rowBytes := w * 4
				bottomUp := stride < 0
				for y := 0; y < h; y++ {
					sy := y
					if bottomUp {
						sy = h - 1 - y
					}
					sRow := raw[sy*absStride : sy*absStride+rowBytes]
					dRow := rgbaBuf.Pix[y*rgbaBuf.Stride : y*rgbaBuf.Stride+rowBytes]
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
				jpegOut.Reset()
				q := 75
				if quality != nil {
					q = max(20, min(95, quality()))
				}
				if encodeFastJPEG(&jpegOut, rgbaBuf, q) == nil && jpegOut.Len() > 0 {
					jpgBytes = make([]byte, jpegOut.Len())
					copy(jpgBytes, jpegOut.Bytes())
				}
			}
		}

		// IMFMediaBuffer::Unlock = slot 4
		syscall.SyscallN(comVtbl(mediaBuf, 4), mediaBuf)
		comRelease(&mediaBuf)

		if len(jpgBytes) > 0 {
			if !onFrame(w, h, jpgBytes) {
				return nil
			}
		}
	}
}
