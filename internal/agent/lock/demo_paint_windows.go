//go:build windows

package lock

import (
	"bytes"
	"image"
	"image/jpeg"
	"unsafe"
)

func paintDemoFrame(hwnd, hdc uintptr) {
	var rc winRECT
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	cw := rc.Right - rc.Left
	ch := rc.Bottom - rc.Top
	if cw <= 0 || ch <= 0 {
		return
	}

	demoMu.Lock()
	fw, fh := demoFrameW, demoFrameH
	pix := demoFrameBGRA
	demoMu.Unlock()

	bb := demoBackBufs[hwnd]
	if bb == nil {
		bb = &demoBackBuf{}
		demoBackBufs[hwnd] = bb
	}
	if bb.dc == 0 {
		bb.dc, _, _ = pDemoCreateCompatDC.Call(hdc)
	}
	if bb.dc != 0 && (bb.bmp == 0 || bb.w != cw || bb.h != ch) {
		if bb.bmp != 0 {
			pDeleteObject.Call(bb.bmp)
			bb.bmp = 0
		}
		bb.bmp, _, _ = pDemoCreateCompatBmp.Call(hdc, uintptr(cw), uintptr(ch))
		bb.w = cw
		bb.h = ch
	}
	if bb.dc != 0 && bb.bmp != 0 {
		oldBmp, _, _ := pSelectObject.Call(bb.dc, bb.bmp)
		drawTarget := bb.dc

		blackBrush, _, _ := pCreateSolidBrush.Call(0x00000000)
		if fw > 0 && fh > 0 && len(pix) > 0 {
			dstW := cw
			dstH := (cw * int32(fh)) / int32(fw)
			if dstH > ch {
				dstH = ch
				dstW = (ch * int32(fw)) / int32(fh)
			}
			dstX := (cw - dstW) / 2
			dstY := (ch - dstH) / 2

			if dstY > 0 {
				top := winRECT{0, 0, cw, dstY}
				bot := winRECT{0, dstY + dstH, cw, ch}
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&top)), blackBrush)
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&bot)), blackBrush)
			}
			if dstX > 0 {
				left := winRECT{0, 0, dstX, ch}
				right := winRECT{dstX + dstW, 0, cw, ch}
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&left)), blackBrush)
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&right)), blackBrush)
			}

			bmi := winBITMAPINFOHEADER{
				BiSize:        uint32(unsafe.Sizeof(winBITMAPINFOHEADER{})),
				BiWidth:       int32(fw),
				BiHeight:      -int32(fh),
				BiPlanes:      1,
				BiBitCount:    32,
				BiCompression: 0,
			}
			pSetStretchBltMode.Call(drawTarget, halftoneMode)
			pStretchDIBits.Call(
				drawTarget,
				uintptr(dstX), uintptr(dstY), uintptr(dstW), uintptr(dstH),
				0, 0, uintptr(fw), uintptr(fh),
				uintptr(unsafe.Pointer(&pix[0])),
				uintptr(unsafe.Pointer(&bmi)),
				dibRGBColors,
				srcCopy,
			)
		} else {
			pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&rc)), blackBrush)
		}
		pDeleteObject.Call(blackBrush)

		pDemoBitBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), bb.dc, 0, 0, srcCopy)
		pSelectObject.Call(bb.dc, oldBmp)
		return
	}
}

func decodeAndPaintDemoFrame(jpegBytes []byte) {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	bgra := make([]byte, w*h*4)
	switch src := img.(type) {
	case *image.YCbCr:
		yBase := src.Y
		cbBase := src.Cb
		crBase := src.Cr
		yStride := src.YStride
		cStride := src.CStride
		sr := src.SubsampleRatio
		di := 0
		for y := 0; y < h; y++ {
			yi := (y + b.Min.Y - src.Rect.Min.Y) * yStride
			cy := y + b.Min.Y - src.Rect.Min.Y
			switch sr {
			case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440:
				cy /= 2
			}
			ciRow := cy * cStride
			for x := 0; x < w; x++ {
				cx := x + b.Min.X - src.Rect.Min.X
				yy := int32(yBase[yi+cx]) * 0x10101
				switch sr {
				case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio422:
					cx /= 2
				case image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410:
					cx /= 4
				}
				cb := int32(cbBase[ciRow+cx]) - 128
				cr := int32(crBase[ciRow+cx]) - 128
				r := (yy + 91881*cr) >> 16
				g := (yy - 22554*cb - 46802*cr) >> 16
				bl := (yy + 116130*cb) >> 16
				if r < 0 {
					r = 0
				} else if r > 255 {
					r = 255
				}
				if g < 0 {
					g = 0
				} else if g > 255 {
					g = 255
				}
				if bl < 0 {
					bl = 0
				} else if bl > 255 {
					bl = 255
				}
				bgra[di+0] = byte(bl)
				bgra[di+1] = byte(g)
				bgra[di+2] = byte(r)
				bgra[di+3] = 255
				di += 4
			}
		}
	default:
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := src.At(x, y).RGBA()
				bgra[i+0] = uint8(bl >> 8)
				bgra[i+1] = uint8(g >> 8)
				bgra[i+2] = uint8(r >> 8)
				bgra[i+3] = uint8(a >> 8)
				i += 4
			}
		}
	}

	demoMu.Lock()
	demoFrameW = w
	demoFrameH = h
	demoFrameBGRA = bgra
	hwnds := append([]uintptr(nil), demoHWNDs...)
	demoMu.Unlock()

	for _, hwnd := range hwnds {
		if hwnd != 0 {
			pInvalidateRect.Call(hwnd, 0, 0)
		}
	}
}
