//go:build (!darwin || !cgo) && !(windows && amd64)

package codec

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
)

func DecodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	return nil
}
