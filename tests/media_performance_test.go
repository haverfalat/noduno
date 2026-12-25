package tests

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	fynetest "fyne.io/fyne/v2/test"

	"noduno/internal/admin/media"
	"noduno/internal/admin/state"
	"noduno/internal/agent/screen"
	"noduno/pkg/client"
	"noduno/pkg/media/codec"
)

func BenchmarkVideoPreview(b *testing.B) {
	app := fynetest.NewApp()
	b.Cleanup(app.Quit)

	for _, tc := range []struct {
		name          string
		width, height int
		patch         bool
	}{
		{"camera-720p", 1280, 720, false},
		{"screen-1080p", 1920, 1080, false},
		{"screen-1080p-small-patch", 1920, 1080, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			img := image.NewRGBA(image.Rect(0, 0, tc.width, tc.height))
			for y := range tc.height {
				for x := range tc.width {
					i := img.PixOffset(x, y)
					img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(x), byte(y), byte(x+y), 255
				}
			}
			var data bytes.Buffer
			if err := jpeg.Encode(&data, img, &jpeg.Options{Quality: 75}); err != nil {
				b.Fatal(err)
			}
			full := client.MediaFrame{Width: tc.width, Height: tc.height, Format: "jpeg", Data: data.Bytes()}
			frame := full
			scope := state.NewScope()
			scope.Close()
			preview := &media.VideoPreview{Scope: scope, Since: time.Now(), Show: func(image.Image, string) {}}
			if tc.patch {
				if err := preview.Submit(full); err != nil {
					b.Fatal(err)
				}
				preview.Render()
				var patch bytes.Buffer
				if err := png.Encode(&patch, img.SubImage(image.Rect(0, 0, 64, 64))); err != nil {
					b.Fatal(err)
				}
				frame.Format, frame.Data, frame.Patch = "png", patch.Bytes(), true
			}

			b.ReportAllocs()
			for b.Loop() {
				frame.Seq++
				if err := preview.Submit(frame); err != nil {
					b.Fatal(err)
				}
				preview.Render()
			}
		})
	}
}

func BenchmarkJPEGDecode1080p(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(i), byte(i>>7), byte(i>>14), 255
	}
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, img, &jpeg.Options{Quality: 75}); err != nil {
		b.Fatal(err)
	}
	b.Run("platform", func(b *testing.B) {
		dst := image.NewRGBA(img.Bounds())
		b.ReportAllocs()
		for b.Loop() {
			if err := codec.DecodeJPEGIntoRGBA(jpegData.Bytes(), dst); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("stdlib", func(b *testing.B) {
		dst := image.NewRGBA(img.Bounds())
		b.ReportAllocs()
		for b.Loop() {
			decoded, err := jpeg.Decode(bytes.NewReader(jpegData.Bytes()))
			if err != nil {
				b.Fatal(err)
			}
			draw.Draw(dst, dst.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
		}
	})
}

func BenchmarkScreenPNGEncoding(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(i), byte(i>>7), byte(i>>14), 255
	}
	b.Run("fresh", func(b *testing.B) {
		var out bytes.Buffer
		b.ReportAllocs()
		for b.Loop() {
			enc := png.Encoder{CompressionLevel: png.BestSpeed}
			out.Reset()
			if err := enc.Encode(&out, img); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("reused", func(b *testing.B) {
		var out bytes.Buffer
		var enc codec.PNGStreamEncoder
		b.ReportAllocs()
		for b.Loop() {
			out.Reset()
			if err := enc.Encode(&out, img); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkBGRACodec1080p(b *testing.B) {
	const w, h = 1920, 1080
	bgra := make([]byte, w*h*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = byte(i), byte(i>>7), byte(i>>14), 255
	}
	var jpg bytes.Buffer
	if err := codec.EncodeBGRAJPEG(&jpg, bgra, w*4, w, h, 78); err != nil {
		b.Fatal(err)
	}
	b.Run("encode-bgra", func(b *testing.B) {
		var out bytes.Buffer
		b.ReportAllocs()
		for b.Loop() {
			out.Reset()
			if err := codec.EncodeBGRAJPEG(&out, bgra, w*4, w, h, 78); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("decode-bgra", func(b *testing.B) {
		dst := make([]byte, w*h*4)
		b.ReportAllocs()
		for b.Loop() {
			if err := codec.DecodeJPEGIntoBGRA(jpg.Bytes(), dst, w*4, w, h); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkDesktopTiles1080p(b *testing.B) {
	const w, h = 1920, 1080
	prev := image.NewRGBA(image.Rect(0, 0, w, h))
	cur := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 64; y < 320; y++ {
		for x := 128; x < 640; x++ {
			i := cur.PixOffset(x, y)
			cur.Pix[i], cur.Pix[i+1], cur.Pix[i+2], cur.Pix[i+3] = 200, 120, 40, 255
		}
	}
	var buf bytes.Buffer
	var scratch *image.RGBA
	b.ReportAllocs()
	for b.Loop() {
		buf.Reset()
		img, patch, _, _ := screen.DesktopRegionInto(prev, cur, true, true, &buf, &scratch)
		if img == nil || !patch {
			b.Fatal("expected tiled patch")
		}
	}
}
