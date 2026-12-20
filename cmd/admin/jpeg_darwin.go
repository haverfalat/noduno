//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreGraphics -framework CoreFoundation
#include <ImageIO/ImageIO.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>

static int nodunoDecodeJPEGRGBA(const unsigned char *data, size_t len, unsigned char *dst, int dstW, int dstH, int dstStride) {
	CFDataRef cfData = CFDataCreateWithBytesNoCopy(kCFAllocatorDefault, data, (CFIndex)len, kCFAllocatorNull);
	if (!cfData) return 0;
	CGImageSourceRef src = CGImageSourceCreateWithData(cfData, NULL);
	CFRelease(cfData);
	if (!src) return 0;
	CGImageRef img = CGImageSourceCreateImageAtIndex(src, 0, NULL);
	CFRelease(src);
	if (!img) return 0;
	if ((int)CGImageGetWidth(img) != dstW || (int)CGImageGetHeight(img) != dstH) {
		CGImageRelease(img);
		return 0;
	}
	CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
	if (!cs) {
		CGImageRelease(img);
		return 0;
	}
	CGContextRef ctx = CGBitmapContextCreate(dst, (size_t)dstW, (size_t)dstH, 8, (size_t)dstStride, cs,
		kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big);
	CGColorSpaceRelease(cs);
	if (!ctx) {
		CGImageRelease(img);
		return 0;
	}
	CGContextDrawImage(ctx, CGRectMake(0, 0, dstW, dstH), img);
	CGContextRelease(ctx);
	CGImageRelease(img);
	return 1;
}
*/
import "C"

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"unsafe"
)

// decodeJPEGIntoRGBA decodes JPEG bytes directly into dst using macOS hardware-accelerated ImageIO.
// Falls back to Go's image/jpeg if ImageIO rejects the buffer.
func decodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if len(data) > 0 && w > 0 && h > 0 && len(dst.Pix) >= h*dst.Stride {
		ok := C.nodunoDecodeJPEGRGBA(
			(*C.uchar)(unsafe.Pointer(&data[0])),
			C.size_t(len(data)),
			(*C.uchar)(unsafe.Pointer(&dst.Pix[0])),
			C.int(w),
			C.int(h),
			C.int(dst.Stride),
		)
		if ok == 1 {
			return nil
		}
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	draw.Draw(dst, b, img, img.Bounds().Min, draw.Src)
	return nil
}
