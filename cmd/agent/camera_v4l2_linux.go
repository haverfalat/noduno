//go:build linux

package main

import (
	"fmt"
	"image"
	"image/jpeg"
	"bytes"
	"syscall"
	"time"
	"unsafe"
)

// Minimal Linux V4L2 ioctl definitions for zero-dependency camera capture.
const (
	v4l2BufTypeVideoCapture = 1
	v4l2MemoryMmap          = 1
	v4l2PixFmtYUYV          = 0x56595559 // 'YUYV'
	v4l2PixFmtMJPEG         = 0x47504a4d // 'MJPG'

	vidiocSFmt     = 0xC0D05605 // _IOWR('V', 5, struct v4l2_format) [208 bytes on amd64]
	vidiocReqBufs  = 0xC0145608 // _IOWR('V', 8, struct v4l2_requestbuffers) [20 bytes]
	vidiocQueryBuf = 0xC0585609 // _IOWR('V', 9, struct v4l2_buffer) [88 bytes on 64-bit]
	vidiocQBuf     = 0xC058560F // _IOWR('V', 15, struct v4l2_buffer)
	vidiocDQBuf    = 0xC0585611 // _IOWR('V', 17, struct v4l2_buffer)
	vidiocStreamOn = 0x40045612 // _IOW('V', 18, int)
	vidiocStreamOff = 0x40045613 // _IOW('V', 19, int)
)

type v4l2PixFormat struct {
	Width        uint32
	Height       uint32
	PixelFormat  uint32
	Field        uint32
	BytesPerLine uint32
	SizeImage    uint32
	Colorspace   uint32
	Priv         uint32
	Flags        uint32
	Enc          uint32
	Quantization uint32
	XferFunc     uint32
}

type v4l2Format struct {
	Type uint32
	_    uint32 // alignment padding on 64-bit
	Pix  v4l2PixFormat
	_    [208 - 8 - 48]byte
}

type v4l2RequestBuffers struct {
	Count        uint32
	Type         uint32
	Memory       uint32
	Capabilities uint32
	Flags        uint8
	Reserved     [3]uint8
}

type v4l2Timecode struct {
	Type     uint32
	Flags    uint32
	Frames   uint8
	Seconds  uint8
	Minutes  uint8
	Hours    uint8
	Userbits [4]uint8
}

type v4l2Buffer struct {
	Index     uint32
	Type      uint32
	BytesUsed uint32
	Flags     uint32
	Field     uint32
	_         uint32 // pad to 8-byte align for timeval
	Timestamp syscall.Timeval
	Timecode  v4l2Timecode
	Sequence  uint32
	Memory    uint32
	MOffset   uint32
	_         uint32 // union pad to 8 bytes
	Length    uint32
	Reserved2 uint32
	RequestFD int32
	_         uint32 // struct size = 88 bytes on 64-bit
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func v4l2SetFormat(fd, w, h int, pixFmt uint32) (v4l2Format, error) {
	var f v4l2Format
	f.Type = v4l2BufTypeVideoCapture
	f.Pix.Width = uint32(w)
	f.Pix.Height = uint32(h)
	f.Pix.PixelFormat = pixFmt
	err := ioctl(fd, vidiocSFmt, unsafe.Pointer(&f))
	return f, err
}

func streamCameraV4L2(deviceID string, reqW, reqH, fps int, quality func() int, stop <-chan struct{}, onFrame func(w, h int, data []byte, isJPEG bool) bool) error {
	if unsafe.Sizeof(v4l2Format{}) != 208 || unsafe.Sizeof(v4l2Buffer{}) != 88 {
		return fmt.Errorf("v4l2 struct layout unsupported on this arch")
	}
	fd, err := syscall.Open(deviceID, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	// Prefer native hardware MJPEG; fall back to raw YUYV encoded in pure Go.
	f, err := v4l2SetFormat(fd, reqW, reqH, v4l2PixFmtMJPEG)
	if err != nil || f.Pix.PixelFormat != v4l2PixFmtMJPEG {
		f, err = v4l2SetFormat(fd, reqW, reqH, v4l2PixFmtYUYV)
		if err != nil || f.Pix.PixelFormat != v4l2PixFmtYUYV {
			return fmt.Errorf("camera does not support MJPEG or YUYV")
		}
	}
	w, h := int(f.Pix.Width), int(f.Pix.Height)
	isMJPEG := f.Pix.PixelFormat == v4l2PixFmtMJPEG

	const numBufs = 3
	rb := v4l2RequestBuffers{Count: numBufs, Type: v4l2BufTypeVideoCapture, Memory: v4l2MemoryMmap}
	if err := ioctl(fd, vidiocReqBufs, unsafe.Pointer(&rb)); err != nil || rb.Count == 0 {
		return fmt.Errorf("VIDIOC_REQBUFS failed: %v", err)
	}

	mapped := make([][]byte, rb.Count)
	defer func() {
		for _, m := range mapped {
			if m != nil {
				_ = syscall.Munmap(m)
			}
		}
	}()
	for i := uint32(0); i < rb.Count; i++ {
		var b v4l2Buffer
		b.Type = v4l2BufTypeVideoCapture
		b.Memory = v4l2MemoryMmap
		b.Index = i
		if err := ioctl(fd, vidiocQueryBuf, unsafe.Pointer(&b)); err != nil {
			return fmt.Errorf("VIDIOC_QUERYBUF failed: %w", err)
		}
		mem, err := syscall.Mmap(fd, int64(b.MOffset), int(b.Length), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
		if err != nil {
			return fmt.Errorf("mmap failed: %w", err)
		}
		mapped[i] = mem
		if err := ioctl(fd, vidiocQBuf, unsafe.Pointer(&b)); err != nil {
			return fmt.Errorf("VIDIOC_QBUF failed: %w", err)
		}
	}

	bufType := uint32(v4l2BufTypeVideoCapture)
	if err := ioctl(fd, vidiocStreamOn, unsafe.Pointer(&bufType)); err != nil {
		return fmt.Errorf("VIDIOC_STREAMON failed: %w", err)
	}
	defer func() { _ = ioctl(fd, vidiocStreamOff, unsafe.Pointer(&bufType)) }()

	if fps < 1 {
		fps = 15
	}
	interval := time.Second / time.Duration(fps)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var jpegBuf bytes.Buffer
	var rgba *image.RGBA
	for {
		select {
		case <-stop:
			return nil
		case <-ticker.C:
			var b v4l2Buffer
			b.Type = v4l2BufTypeVideoCapture
			b.Memory = v4l2MemoryMmap
			if err := ioctl(fd, vidiocDQBuf, unsafe.Pointer(&b)); err != nil {
				continue
			}
			raw := mapped[b.Index]
			n := int(b.BytesUsed)
			if n > len(raw) {
				n = len(raw)
			}
			var payload []byte
			if isMJPEG {
				payload = make([]byte, n)
				copy(payload, raw[:n])
			} else if n >= w*h*2 {
				if rgba == nil || rgba.Bounds().Dx() != w || rgba.Bounds().Dy() != h {
					rgba = image.NewRGBA(image.Rect(0, 0, w, h))
				}
				yuyvToRGBA(raw[:w*h*2], w, h, rgba)
				jpegBuf.Reset()
				q := quality()
				if q < 10 || q > 95 {
					q = 75
				}
				if err := jpeg.Encode(&jpegBuf, rgba, &jpeg.Options{Quality: q}); err == nil {
					payload = jpegBuf.Bytes()
				}
			}
			_ = ioctl(fd, vidiocQBuf, unsafe.Pointer(&b))
			if len(payload) > 0 && !onFrame(w, h, payload, true) {
				return nil
			}
		}
	}
}

func yuyvToRGBA(src []byte, w, h int, dst *image.RGBA) {
	pix := dst.Pix
	di := 0
	for si := 0; si+3 < len(src) && di+7 < len(pix); si += 4 {
		y0 := int(src[si])
		u := int(src[si+1]) - 128
		y1 := int(src[si+2])
		v := int(src[si+3]) - 128

		rOff := (359 * v) >> 8
		gOff := (-88*u - 183*v) >> 8
		bOff := (454 * u) >> 8

		pix[di] = clampU8(y0 + rOff)
		pix[di+1] = clampU8(y0 + gOff)
		pix[di+2] = clampU8(y0 + bOff)
		pix[di+3] = 255

		pix[di+4] = clampU8(y1 + rOff)
		pix[di+5] = clampU8(y1 + gOff)
		pix[di+6] = clampU8(y1 + bOff)
		pix[di+7] = 255
		di += 8
	}
}

func clampU8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
