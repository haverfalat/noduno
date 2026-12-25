//go:build windows && amd64

package screen

import (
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
	d.scaledSlot ^= 1
	img := d.scaledBufs[d.scaledSlot]
	if img == nil || img.Rect.Dx() != dstW || img.Rect.Dy() != dstH {
		img = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		d.scaledBufs[d.scaledSlot] = img
	}
	d.lastScaleW = dstW
	d.lastScaleH = dstH
	scaleBGRAToRGBAInto(img, src, pitch, d.srcW, d.srcH, dstW, dstH)
	return img, nil
}
