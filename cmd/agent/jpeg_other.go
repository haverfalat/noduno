//go:build (!darwin || !cgo) && !(windows && amd64)

package main

import (
	"bytes"
	"image"
	"image/jpeg"
)

func encodeFastJPEG(buf *bytes.Buffer, img image.Image, quality int) error {
	return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
}
