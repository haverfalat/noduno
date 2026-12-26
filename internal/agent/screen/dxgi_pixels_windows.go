//go:build windows && amd64

package screen

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	halfToSRGBOnce sync.Once
	halfToSRGBLUT  [65536]uint8
)

func isSupportedDXGIFormat(f uint32) bool {
	switch f {
	case dxgiFormatB8G8R8A8Unorm,
		dxgiFormatR8G8B8A8Unorm,
		dxgiFormatR10G10B10A2Unorm,
		dxgiFormatR16G16B16A16Float:
		return true
	default:
		return false
	}
}

func dxgiBytesPerPixel(f uint32) int {
	if f == dxgiFormatR16G16B16A16Float {
		return 8
	}
	return 4
}

func halfToFloat32(h uint16) float64 {
	sign := uint32((h >> 15) & 1)
	exp := uint32((h >> 10) & 0x1F)
	mant := uint32(h & 0x3FF)

	var bits uint32
	switch exp {
	case 0:
		if mant == 0 {
			bits = sign << 31
		} else {
			exp = 1
			for (mant & 0x400) == 0 {
				mant <<= 1
				exp--
			}
			mant &= 0x3FF
			bits = (sign << 31) | ((exp + 112) << 23) | (mant << 13)
		}
	case 0x1F:
		bits = (sign << 31) | (0xFF << 23) | (mant << 13)
	default:
		bits = (sign << 31) | ((exp + 112) << 23) | (mant << 13)
	}
	return float64(math.Float32frombits(bits))
}

func initHalfToSRGBLUT() {
	halfToSRGBOnce.Do(func() {
		for i := 0; i < 65536; i++ {
			v := halfToFloat32(uint16(i))
			if math.IsNaN(v) || v <= 0 {
				halfToSRGBLUT[i] = 0
				continue
			}
			if v >= 1 {
				halfToSRGBLUT[i] = 255
				continue
			}
			var srgb float64
			if v <= 0.0031308 {
				srgb = 12.92 * v
			} else {
				srgb = 1.055*math.Pow(v, 1.0/2.4) - 0.055
			}
			n := int(srgb*255.0 + 0.5)
			if n < 0 {
				n = 0
			} else if n > 255 {
				n = 255
			}
			halfToSRGBLUT[i] = uint8(n)
		}
	})
}

func scaleRGBA8ToRGBAInto(img *image.RGBA, src []byte, srcPitch, srcW, srcH, dstW, dstH int) {
	stepX := (srcW << 16) / dstW
	stepY := (srcH << 16) / dstH
	rowBytes := dstW * 4
	for y := 0; y < dstH; y++ {
		sy := (y * stepY) >> 16
		sRow := src[sy*srcPitch : sy*srcPitch+srcW*4]
		dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
		fx := 0
		for di := 0; di < rowBytes; di += 4 {
			si := (fx >> 16) * 4
			v := binary.LittleEndian.Uint32(sRow[si:])
			binary.LittleEndian.PutUint32(dRow[di:], v|0xFF000000)
			fx += stepX
		}
	}
}

func scaleR10G10B10A2ToRGBAInto(img *image.RGBA, src []byte, srcPitch, srcW, srcH, dstW, dstH int) {
	stepX := (srcW << 16) / dstW
	stepY := (srcH << 16) / dstH
	rowBytes := dstW * 4
	for y := 0; y < dstH; y++ {
		sy := (y * stepY) >> 16
		sRow := src[sy*srcPitch : sy*srcPitch+srcW*4]
		dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
		fx := 0
		for di := 0; di < rowBytes; di += 4 {
			si := (fx >> 16) * 4
			v := binary.LittleEndian.Uint32(sRow[si:])
			dRow[di] = byte((v & 0x3FF) >> 2)
			dRow[di+1] = byte(((v >> 10) & 0x3FF) >> 2)
			dRow[di+2] = byte(((v >> 20) & 0x3FF) >> 2)
			dRow[di+3] = 255
			fx += stepX
		}
	}
}

func scaleFP16ToRGBAInto(img *image.RGBA, src []byte, srcPitch, srcW, srcH, dstW, dstH int) {
	initHalfToSRGBLUT()
	stepX := (srcW << 16) / dstW
	stepY := (srcH << 16) / dstH
	rowBytes := dstW * 4
	if dstW == srcW && dstH == srcH {
		for y := 0; y < dstH; y++ {
			sRow := src[y*srcPitch : y*srcPitch+srcW*8]
			dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
			si := 0
			for di := 0; di < rowBytes; di += 4 {
				dRow[di] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si:])]
				dRow[di+1] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si+2:])]
				dRow[di+2] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si+4:])]
				dRow[di+3] = 255
				si += 8
			}
		}
		return
	}
	for y := 0; y < dstH; y++ {
		sy := (y * stepY) >> 16
		sRow := src[sy*srcPitch : sy*srcPitch+srcW*8]
		dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
		fx := 0
		for di := 0; di < rowBytes; di += 4 {
			si := (fx >> 16) * 8
			dRow[di] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si:])]
			dRow[di+1] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si+2:])]
			dRow[di+2] = halfToSRGBLUT[binary.LittleEndian.Uint16(sRow[si+4:])]
			dRow[di+3] = 255
			fx += stepX
		}
	}
}

func (d *dxgiCapturer) mapStagingLocked(scale float64) (*image.RGBA, error) {
	var mapped d3d11MappedSubresource

	mhr, _, _ := syscall.SyscallN(comVtbl(d.ctx, 14), d.ctx, d.staging, 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if uint32(mhr) != 0 || mapped.PData == 0 {
		return nil, fmt.Errorf("D3D11 Map failed: 0x%x", uint32(mhr))
	}

	defer syscall.SyscallN(comVtbl(d.ctx, 15), d.ctx, d.staging, 0)

	pitch := int(mapped.RowPitch)
	bpp := dxgiBytesPerPixel(d.srcFormat)
	if pitch < d.srcW*bpp {
		return nil, fmt.Errorf("invalid row pitch %d", pitch)
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(mapped.PData)), d.srcH*pitch)
	dstW := max(1, int(float64(d.srcW)*scale))
	dstH := max(1, int(float64(d.srcH)*scale))
	d.scaledSlot ^= 1
	img := d.scaledBufs[d.scaledSlot]
	if img == nil || img.Rect.Dx() != dstW || img.Rect.Dy() != dstH {
		img = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		d.scaledBufs[d.scaledSlot] = img
	}
	d.lastScaleW = dstW
	d.lastScaleH = dstH
	switch d.srcFormat {
	case dxgiFormatR16G16B16A16Float:
		scaleFP16ToRGBAInto(img, src, pitch, d.srcW, d.srcH, dstW, dstH)
	case dxgiFormatR10G10B10A2Unorm:
		scaleR10G10B10A2ToRGBAInto(img, src, pitch, d.srcW, d.srcH, dstW, dstH)
	case dxgiFormatR8G8B8A8Unorm:
		scaleRGBA8ToRGBAInto(img, src, pitch, d.srcW, d.srcH, dstW, dstH)
	default:
		scaleBGRAToRGBAInto(img, src, pitch, d.srcW, d.srcH, dstW, dstH)
	}
	return img, nil
}
