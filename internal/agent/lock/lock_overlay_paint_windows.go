//go:build windows

package lock

import (
	"strings"
	"syscall"
	"unsafe"
)

func paintLockOverlay(hwnd, hdc uintptr, rc winRECT) {
	helperLockMu.Lock()
	st := helperLockState
	helperLockMu.Unlock()

	if st.MonitorOff {
		blackBrush, _, _ := pCreateSolidBrush.Call(0x00000000)
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), blackBrush)
		pDeleteObject.Call(blackBrush)
		return
	}

	bgBrush, _, _ := pCreateSolidBrush.Call(0x00170F0B)
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), bgBrush)
	pDeleteObject.Call(bgBrush)

	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top
	cx, cy := w/2, h/2-40

	pen, _, _ := pCreatePen.Call(0, 6, 0x00F6823B)
	oldPen, _, _ := pSelectObject.Call(hdc, pen)
	nullBrush, _, _ := pGetStockObject.Call(5)
	oldBrush, _, _ := pSelectObject.Call(hdc, nullBrush)
	pArc.Call(hdc, uintptr(cx-26), uintptr(cy-72), uintptr(cx+26), uintptr(cy-12),
		uintptr(cx+26), uintptr(cy-42), uintptr(cx-26), uintptr(cy-42))
	pSelectObject.Call(hdc, oldBrush)
	pSelectObject.Call(hdc, oldPen)
	pDeleteObject.Call(pen)

	bodyBrush, _, _ := pCreateSolidBrush.Call(0x00F6823B)
	bodyPen, _, _ := pCreatePen.Call(0, 2, 0x00F6823B)
	oldPen, _, _ = pSelectObject.Call(hdc, bodyPen)
	oldBrush, _, _ = pSelectObject.Call(hdc, bodyBrush)
	pRoundRect.Call(hdc, uintptr(cx-40), uintptr(cy-36), uintptr(cx+40), uintptr(cy+32), 14, 14)
	pSelectObject.Call(hdc, oldBrush)
	pSelectObject.Call(hdc, oldPen)
	pDeleteObject.Call(bodyBrush)
	pDeleteObject.Call(bodyPen)

	holeBrush, _, _ := pCreateSolidBrush.Call(0x00170F0B)
	oldBrush, _, _ = pSelectObject.Call(hdc, holeBrush)
	pEllipse.Call(hdc, uintptr(cx-8), uintptr(cy-12), uintptr(cx+8), uintptr(cy+4))
	pSelectObject.Call(hdc, oldBrush)
	pDeleteObject.Call(holeBrush)

	pSetBkMode.Call(hdc, 1)
	fontName, _ := syscall.UTF16PtrFromString("Segoe UI")
	titleFont, _, _ := pCreateFontW.Call(36, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
	oldFont, _, _ := pSelectObject.Call(hdc, titleFont)
	pSetTextColor.Call(hdc, 0x00F8FAFC)
	titleRect := winRECT{Left: 40, Top: cy + 52, Right: w - 40, Bottom: cy + 104}
	titlePtr, _ := syscall.UTF16PtrFromString("Screen Locked")
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(titlePtr)), ^uintptr(0), uintptr(unsafe.Pointer(&titleRect)), 0x1|0x10)
	pSelectObject.Call(hdc, oldFont)
	pDeleteObject.Call(titleFont)

	msgText := strings.TrimSpace(st.LockMessage)
	if msgText == "" {
		msgText = "This workstation has been locked by your administrator."
	}
	subFont, _, _ := pCreateFontW.Call(22, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
	oldFont, _, _ = pSelectObject.Call(hdc, subFont)
	pSetTextColor.Call(hdc, 0x00B8A394)
	subRect := winRECT{Left: 80, Top: cy + 112, Right: w - 80, Bottom: h - 40}
	subPtr, _ := syscall.UTF16PtrFromString(msgText)
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(subPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&subRect)), 0x1|0x10)
	pSelectObject.Call(hdc, oldFont)
	pDeleteObject.Call(subFont)
}
