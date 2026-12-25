//go:build (!darwin || !cgo) && !(windows && amd64)

package codec

import (
	"bytes"
	"image"
	"image/jpeg"
)

func EncodeJPEG(buf *bytes.Buffer, img image.Image, quality int) error {
	return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
}
