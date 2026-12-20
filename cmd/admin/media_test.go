package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"noduno/internal/client"
)

func TestDesktopPatchReference(t *testing.T) {
	var v videoPreview
	var buf bytes.Buffer
	base := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if err := png.Encode(&buf, base); err != nil {
		t.Fatal(err)
	}
	prev, err := v.decode(client.MediaFrame{Format: "png", Seq: 1, Data: buf.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	patch := image.NewRGBA(image.Rect(0, 0, 16, 16))
	patch.Pix[3] = 255
	if err := png.Encode(&buf, patch); err != nil {
		t.Fatal(err)
	}
	m := client.MediaFrame{Format: "png", Width: 100, Height: 100, Seq: 2, Patch: true, X: 48, Y: 16, Data: buf.Bytes()}
	cur, err := v.decode(m)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, a := prev.At(48, 16).RGBA()
	_, _, _, b := cur.At(48, 16).RGBA()
	if a != 0 || b != 65535 {
		t.Fatal("patch damaged published pixels")
	}
	if _, err = v.decode(m); err == nil {
		t.Fatal("duplicate sequence accepted")
	}
	m.Seq = 3
	m.X = 95
	if _, err = v.decode(m); err == nil {
		t.Fatal("out of bounds patch accepted")
	}
}

func TestTileDecode(t *testing.T) {
	v := videoPreview{base: image.NewRGBA(image.Rect(0, 0, 1440, 810)), seq: 10}
	im := image.NewRGBA(image.Rect(0, 0, 128, 64))
	im.Pix[im.PixOffset(95, 41)+3] = 255
	var buf bytes.Buffer
	buf.Write([]byte{0, 0, 0, 0, 5, 128, 3, 0})
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	m := client.MediaFrame{Format: "png", Seq: 11, Patch: true, Width: 1440, Height: 810, X: 65535, Y: 2, Data: buf.Bytes()}
	out, err := v.decode(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := out.At(1439, 809).RGBA(); a != 65535 {
		t.Fatal("edge tile lost")
	}
	m.Seq++
	m.Data[4] = 255
	if _, err := v.decode(m); err == nil {
		t.Fatal("invalid origin")
	}
}
