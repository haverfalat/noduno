//go:build windows && !amd64

package main

import (
	"encoding/binary"
	"fmt"
	"image"
)

func captureDXGI(_ winRect, _ float64) (*image.RGBA, error) {
	return nil, fmt.Errorf("dxgi unsupported on this architecture")
}

func streamCameraMF(_, _, _ int, _ func() int, _ <-chan struct{}, _ func(w, h int, jpg []byte) bool) error {
	return fmt.Errorf("media foundation unsupported on this architecture")
}

func scaleBGRAToRGBA(src []byte, srcPitch, srcW, srcH, dstW, dstH int) *image.RGBA {
	img := nextWinCapRGBA(dstW, dstH)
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
		return img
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
	return img
}
