//go:build darwin && cgo

package codec

/*
#cgo LDFLAGS: -framework ImageIO -framework CoreGraphics -framework CoreFoundation
#include <ImageIO/ImageIO.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>

static CGColorSpaceRef nodunoCodecColorSpace(void) {
	static CGColorSpaceRef cs = NULL;
	if (!cs) cs = CGColorSpaceCreateDeviceRGB();
	return cs;
}

static int nodunoEncodeJPEGBitmap(const unsigned char *pix, int w, int h, int stride, CGBitmapInfo bitmapInfo, float quality, unsigned char **outBuf, size_t *outLen) {
	CGColorSpaceRef cs = nodunoCodecColorSpace();
	if (!cs) return 0;
	CGDataProviderRef prov = CGDataProviderCreateWithData(NULL, pix, (size_t)h * (size_t)stride, NULL);
	if (!prov) return 0;
	CGImageRef img = CGImageCreate((size_t)w, (size_t)h, 8, 32, (size_t)stride, cs,
		bitmapInfo, prov, NULL, false, kCGRenderingIntentDefault);
	CGDataProviderRelease(prov);
	if (!img) return 0;

	CFMutableDataRef data = CFDataCreateMutable(kCFAllocatorDefault, 0);
	if (!data) {
		CGImageRelease(img);
		return 0;
	}
	CFStringRef uti = CFSTR("public.jpeg");
	CGImageDestinationRef dest = CGImageDestinationCreateWithData(data, uti, 1, NULL);
	if (!dest) {
		CFRelease(data);
		CGImageRelease(img);
		return 0;
	}
	CFNumberRef qNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberFloatType, &quality);
	const void *keys[1] = { kCGImageDestinationLossyCompressionQuality };
	const void *vals[1] = { qNum };
	CFDictionaryRef opts = CFDictionaryCreate(kCFAllocatorDefault, keys, vals, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CGImageDestinationAddImage(dest, img, opts);
	bool ok = CGImageDestinationFinalize(dest);
	if (opts) CFRelease(opts);
	if (qNum) CFRelease(qNum);
	CFRelease(dest);
	CGImageRelease(img);
	if (!ok) {
		CFRelease(data);
		return 0;
	}
	CFIndex n = CFDataGetLength(data);
	unsigned char *copy = (unsigned char *)malloc((size_t)n);
	if (!copy) {
		CFRelease(data);
		return 0;
	}
	memcpy(copy, CFDataGetBytePtr(data), (size_t)n);
	CFRelease(data);
	*outBuf = copy;
	*outLen = (size_t)n;
	return 1;
}

static int nodunoEncodeJPEGRGBA(const unsigned char *pix, int w, int h, int stride, float quality, unsigned char **outBuf, size_t *outLen) {
	return nodunoEncodeJPEGBitmap(pix, w, h, stride, kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big, quality, outBuf, outLen);
}

static int nodunoEncodeJPEGBGRA(const unsigned char *pix, int w, int h, int stride, float quality, unsigned char **outBuf, size_t *outLen) {
	return nodunoEncodeJPEGBitmap(pix, w, h, stride, kCGImageAlphaNoneSkipFirst | kCGBitmapByteOrder32Little, quality, outBuf, outLen);
}
*/
import "C"

import (
	"bytes"
	"image"
	"image/jpeg"
	"unsafe"
)

func EncodeJPEG(buf *bytes.Buffer, img image.Image, quality int) error {
	if rgba, ok := img.(*image.RGBA); ok {
		b := rgba.Bounds()
		w, h := b.Dx(), b.Dy()
		if w > 0 && h > 0 {
			startOff := rgba.PixOffset(b.Min.X, b.Min.Y)
			if startOff >= 0 && startOff+h*rgba.Stride <= len(rgba.Pix) {
				var outBuf *C.uchar
				var outLen C.size_t
				q := C.float(float64(quality) / 100.0)
				if C.nodunoEncodeJPEGRGBA(
					(*C.uchar)(unsafe.Pointer(&rgba.Pix[startOff])),
					C.int(w),
					C.int(h),
					C.int(rgba.Stride),
					q,
					&outBuf,
					&outLen,
				) == 1 {
					defer C.free(unsafe.Pointer(outBuf))
					buf.Write(unsafe.Slice((*byte)(unsafe.Pointer(outBuf)), int(outLen)))
					return nil
				}
			}
		}
	}
	return jpeg.Encode(buf, img, &jpeg.Options{Quality: quality})
}

func EncodeBGRAJPEG(buf *bytes.Buffer, bgra []byte, stride, w, h, quality int) error {
	if w > 0 && h > 0 && stride >= w*4 && len(bgra) >= (h-1)*stride+w*4 {
		var outBuf *C.uchar
		var outLen C.size_t
		q := C.float(float64(quality) / 100.0)
		if C.nodunoEncodeJPEGBGRA(
			(*C.uchar)(unsafe.Pointer(&bgra[0])),
			C.int(w),
			C.int(h),
			C.int(stride),
			q,
			&outBuf,
			&outLen,
		) == 1 {
			defer C.free(unsafe.Pointer(outBuf))
			buf.Write(unsafe.Slice((*byte)(unsafe.Pointer(outBuf)), int(outLen)))
			return nil
		}
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	SwapRBAlpha255(rgba.Pix, rgba.Stride, bgra, 0, stride, w, h)
	return jpeg.Encode(buf, rgba, &jpeg.Options{Quality: quality})
}
