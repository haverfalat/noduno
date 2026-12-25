//go:build windows

package lock

import (
	"bytes"
	"image/jpeg"
	"unsafe"

	"noduno/pkg/media/codec"
)

var (
	pDemoGetStockObject = lockG32.NewProc("GetStockObject")
	demoDecodeBufs      [2][]byte
	demoDecodeSlot      int
)

const stockBlackBrush = 4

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

		blackBrush, _, _ := pDemoGetStockObject.Call(stockBlackBrush)
		if fw > 0 && fh > 0 && len(pix) >= fw*fh*4 {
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

		pDemoBitBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), bb.dc, 0, 0, srcCopy)
		pSelectObject.Call(bb.dc, oldBmp)
		return
	}
}

func decodeAndPaintDemoFrame(jpegBytes []byte) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpegBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	w, h := cfg.Width, cfg.Height
	need := w * h * 4
	demoDecodeSlot ^= 1
	if cap(demoDecodeBufs[demoDecodeSlot]) < need {
		demoDecodeBufs[demoDecodeSlot] = make([]byte, need)
	}
	bgra := demoDecodeBufs[demoDecodeSlot][:need]
	if err := codec.DecodeJPEGIntoBGRA(jpegBytes, bgra, w*4, w, h); err != nil {
		return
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
