//go:build linux

package camera

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"syscall"
	"time"
	"unsafe"
)

const (
	v4l2BufTypeVideoCapture = 1
	v4l2MemoryMmap          = 1
	v4l2PixFmtYUYV          = 0x56595559
	v4l2PixFmtMJPEG         = 0x47504a4d

	vidiocSFmt      = 0xC0D05605
	vidiocReqBufs   = 0xC0145608
	vidiocQueryBuf  = 0xC0585609
	vidiocQBuf      = 0xC058560F
	vidiocDQBuf     = 0xC0585611
	vidiocStreamOn  = 0x40045612
	vidiocStreamOff = 0x40045613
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
	_    uint32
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
	_         uint32
	Timestamp syscall.Timeval
	Timecode  v4l2Timecode
	Sequence  uint32
	Memory    uint32
	MOffset   uint32
	_         uint32
	Length    uint32
	Reserved2 uint32
	RequestFD int32
	_         uint32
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
	var mjpgScratch []byte
	var ycbcr *image.YCbCr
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
				if cap(mjpgScratch) < n {
					mjpgScratch = make([]byte, n)
				}
				payload = mjpgScratch[:n]
				copy(payload, raw[:n])
			} else if n >= w*h*2 {
				if ycbcr == nil || ycbcr.Rect.Dx() != w || ycbcr.Rect.Dy() != h {
					ycbcr = image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio422)
				}
				yuyvToYCbCr422(raw[:w*h*2], w, h, ycbcr)
				jpegBuf.Reset()
				q := quality()
				if q < 10 || q > 95 {
					q = 75
				}
				if err := jpeg.Encode(&jpegBuf, ycbcr, &jpeg.Options{Quality: q}); err == nil {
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

func yuyvToYCbCr422(src []byte, w, h int, dst *image.YCbCr) {
	yDst, cbDst, crDst := dst.Y, dst.Cb, dst.Cr
	si := 0
	for y := 0; y < h; y++ {
		yi := y * dst.YStride
		ci := y * dst.CStride
		for x := 0; x+1 < w && si+3 < len(src); x += 2 {
			yDst[yi+x] = src[si]
			cbDst[ci] = src[si+1]
			yDst[yi+x+1] = src[si+2]
			crDst[ci] = src[si+3]
			ci++
			si += 4
		}
	}
}
