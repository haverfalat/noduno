//go:build !(windows && amd64) && !(darwin && cgo)

package codec

import (
	"bytes"
	"image"
	"sync"
)

var rgbaScratchPool = sync.Pool{}

func EncodeBGRAJPEG(buf *bytes.Buffer, bgra []byte, stride, w, h, quality int) error {
	need := w * h * 4
	var pix []byte
	if v := rgbaScratchPool.Get(); v != nil {
		if s := v.([]byte); cap(s) >= need {
			pix = s[:need]
		}
	}
	if pix == nil {
		pix = make([]byte, need)
	}
	defer rgbaScratchPool.Put(pix)
	SwapRBAlpha255(pix, w*4, bgra, 0, stride, w, h)
	img := &image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	return EncodeJPEG(buf, img, quality)
}

func DecodeJPEGIntoBGRA(data []byte, dst []byte, stride, w, h int) error {
	need := w * h * 4
	var pix []byte
	if v := rgbaScratchPool.Get(); v != nil {
		if s := v.([]byte); cap(s) >= need {
			pix = s[:need]
		}
	}
	if pix == nil {
		pix = make([]byte, need)
	}
	defer rgbaScratchPool.Put(pix)
	img := &image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	if err := DecodeJPEGIntoRGBA(data, img); err != nil {
		return err
	}
	SwapRBAlpha255(dst, stride, pix, 0, w*4, w, h)
	return nil
}
