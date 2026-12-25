//go:build windows && amd64

package camera

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"noduno/pkg/media/codec"
)

func streamCameraMF(camIdx, reqW, reqH int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, jpg []byte) bool) error {
	if !ensureMF() {
		return fmt.Errorf("Windows Media Foundation unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procCoInitializeEx.Call(0, 0)

	if reqW <= 0 || reqH <= 0 {
		reqW, reqH = 1280, 720
	}

	var devAttrs uintptr
	if hr, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&devAttrs)), 1); uint32(hr) != 0 || devAttrs == 0 {
		return fmt.Errorf("MFCreateAttributes failed")
	}
	defer comRelease(&devAttrs)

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

			syscall.SyscallN(comVtbl(chosenAct, 34), chosenAct)
			comRelease(&chosenAct)
		}
	}()

	var mediaSrc uintptr

	if hr, _, _ := syscall.SyscallN(comVtbl(chosenAct, 33), chosenAct, uintptr(unsafe.Pointer(&iidIMFMediaSource)), uintptr(unsafe.Pointer(&mediaSrc))); uint32(hr) != 0 || mediaSrc == 0 {
		return fmt.Errorf("camera ActivateObject failed (camera may be in use): 0x%x", uint32(hr))
	}
	defer func() {
		if mediaSrc != 0 {

			syscall.SyscallN(comVtbl(mediaSrc, 12), mediaSrc)
			comRelease(&mediaSrc)
		}
	}()

	var rdrAttrs uintptr
	if hr, _, _ := procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&rdrAttrs)), 1); uint32(hr) == 0 && rdrAttrs != 0 {

		syscall.SyscallN(comVtbl(rdrAttrs, 21), rdrAttrs, uintptr(unsafe.Pointer(&mfSourceReaderEnableVideoProcessing)), 1)
		defer comRelease(&rdrAttrs)
	}

	var reader uintptr
	if hr, _, _ := procMFCreateSourceReaderFromMediaSource.Call(mediaSrc, rdrAttrs, uintptr(unsafe.Pointer(&reader))); uint32(hr) != 0 || reader == 0 {
		return fmt.Errorf("MFCreateSourceReaderFromMediaSource failed: 0x%x", uint32(hr))
	}
	defer comRelease(&reader)

	var bestMJPG, bestAny uintptr
	bestMJPGScore, bestAnyScore := int(^uint(0)>>1), int(^uint(0)>>1)
	for idx := uint32(0); idx < 128; idx++ {
		var mt uintptr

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

		bhr, _, _ := syscall.SyscallN(comVtbl(sample, 41), sample, uintptr(unsafe.Pointer(&mediaBuf)))
		comRelease(&sample)
		if uint32(bhr) != 0 || mediaBuf == 0 {
			continue
		}

		var pData uintptr
		var maxLen, curLen uint32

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
				if codec.EncodeJPEG(&jpegOut, rgbaBuf, q) == nil && jpegOut.Len() > 0 {
					jpgBytes = make([]byte, jpegOut.Len())
					copy(jpgBytes, jpegOut.Bytes())
				}
			}
		}

		syscall.SyscallN(comVtbl(mediaBuf, 4), mediaBuf)
		comRelease(&mediaBuf)

		if len(jpgBytes) > 0 {
			if !onFrame(w, h, jpgBytes) {
				return nil
			}
		}
	}
}
