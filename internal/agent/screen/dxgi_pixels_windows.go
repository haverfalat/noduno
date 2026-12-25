//go:build windows && amd64

package screen

import (
	"encoding/binary"
	"fmt"
	"image"
	"syscall"
	"unsafe"
)

func (d *dxgiCapturer) mapStagingLocked(scale float64) (*image.RGBA, error) {
	var mapped d3d11MappedSubresource

	mhr, _, _ := syscall.SyscallN(comVtbl(d.ctx, 14), d.ctx, d.staging, 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if uint32(mhr) != 0 || mapped.PData == 0 {
		return nil, fmt.Errorf("D3D11 Map failed: 0x%x", uint32(mhr))
	}

	defer syscall.SyscallN(comVtbl(d.ctx, 15), d.ctx, d.staging, 0)

	pitch := int(mapped.RowPitch)
	if pitch < d.srcW*4 {
		return nil, fmt.Errorf("invalid row pitch %d", pitch)
	}
	src := unsafe.Slice((*byte)(unsafe.Pointer(mapped.PData)), d.srcH*pitch)
	dstW := max(1, int(float64(d.srcW)*scale))
	dstH := max(1, int(float64(d.srcH)*scale))
	if d.lastScaled == nil || d.lastScaleW != dstW || d.lastScaleH != dstH {
		d.lastScaled = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		d.lastScaleW = dstW
		d.lastScaleH = dstH
	}
	scaleBGRAToRGBAInto(d.lastScaled, src, pitch, d.srcW, d.srcH, dstW, dstH)
	return d.lastScaled, nil
}

func scaleBGRAToRGBA(src []byte, srcPitch, srcW, srcH, dstW, dstH int) *image.RGBA {
	img := nextWinCapRGBA(dstW, dstH)
	scaleBGRAToRGBAInto(img, src, srcPitch, srcW, srcH, dstW, dstH)
	return img
}

func scaleBGRAToRGBAInto(img *image.RGBA, src []byte, srcPitch, srcW, srcH, dstW, dstH int) {
	if dstW == srcW && dstH == srcH {
		rowBytes := dstW * 4
		for y := 0; y < dstH; y++ {
			sRow := src[y*srcPitch : y*srcPitch+rowBytes]
			dRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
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
		return
	}

	stepX := (srcW << 16) / dstW
	stepY := (srcH << 16) / dstH
	for y := 0; y < dstH; y++ {
		sy := (y * stepY) >> 16
		sRow := src[sy*srcPitch:]
		dRow := img.Pix[y*img.Stride:]
		fx := 0
		for x := 0; x < dstW; x++ {
			si := (fx >> 16) * 4
			di := x * 4
			dRow[di+0] = sRow[si+2]
			dRow[di+1] = sRow[si+1]
			dRow[di+2] = sRow[si+0]
			dRow[di+3] = 255
			fx += stepX
		}
	}
}
