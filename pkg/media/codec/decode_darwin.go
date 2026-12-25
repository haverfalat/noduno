//go:build darwin && cgo

package codec

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreGraphics -framework CoreFoundation
#include <ImageIO/ImageIO.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>

static CGColorSpaceRef nodunoDecodeColorSpace(void) {
	static CGColorSpaceRef cs = NULL;
	if (!cs) cs = CGColorSpaceCreateDeviceRGB();
	return cs;
}

static int nodunoDecodeJPEGBitmap(const unsigned char *data, size_t len, unsigned char *dst, int dstW, int dstH, int dstStride, CGBitmapInfo bitmapInfo) {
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
	CGColorSpaceRef cs = nodunoDecodeColorSpace();
	if (!cs) {
		CGImageRelease(img);
		return 0;
	}
	CGContextRef ctx = CGBitmapContextCreate(dst, (size_t)dstW, (size_t)dstH, 8, (size_t)dstStride, cs, bitmapInfo);
	if (!ctx) {
		CGImageRelease(img);
		return 0;
	}
	CGContextDrawImage(ctx, CGRectMake(0, 0, dstW, dstH), img);
	CGContextRelease(ctx);
	CGImageRelease(img);
	return 1;
}

static int nodunoDecodeJPEGRGBA(const unsigned char *data, size_t len, unsigned char *dst, int dstW, int dstH, int dstStride) {
	return nodunoDecodeJPEGBitmap(data, len, dst, dstW, dstH, dstStride, kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big);
}

static int nodunoDecodeJPEGBGRA(const unsigned char *data, size_t len, unsigned char *dst, int dstW, int dstH, int dstStride) {
	return nodunoDecodeJPEGBitmap(data, len, dst, dstW, dstH, dstStride, kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little);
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

func DecodeJPEGIntoRGBA(data []byte, dst *image.RGBA) error {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if len(data) > 0 && w > 0 && h > 0 && len(dst.Pix) >= h*dst.Stride {
		if C.nodunoDecodeJPEGRGBA(
			(*C.uchar)(unsafe.Pointer(&data[0])),
			C.size_t(len(data)),
			(*C.uchar)(unsafe.Pointer(&dst.Pix[0])),
			C.int(w),
			C.int(h),
			C.int(dst.Stride),
		) == 1 {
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

func DecodeJPEGIntoBGRA(data []byte, dst []byte, stride, w, h int) error {
	if len(data) > 0 && w > 0 && h > 0 && stride >= w*4 && len(dst) >= (h-1)*stride+w*4 {
		if C.nodunoDecodeJPEGBGRA(
			(*C.uchar)(unsafe.Pointer(&data[0])),
			C.size_t(len(data)),
			(*C.uchar)(unsafe.Pointer(&dst[0])),
			C.int(w),
			C.int(h),
			C.int(stride),
		) == 1 {
			return nil
		}
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := DecodeJPEGIntoRGBA(data, rgba); err != nil {
		return err
	}
	SwapRBAlpha255(dst, stride, rgba.Pix, 0, rgba.Stride, w, h)
	return nil
}
