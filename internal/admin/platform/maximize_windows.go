//go:build windows

package platform

import (
	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows"
)

var (
	modUser32Max      = windows.NewLazySystemDLL("user32.dll")
	procGetForeground = modUser32Max.NewProc("GetForegroundWindow")
	procShowWindowMax = modUser32Max.NewProc("ShowWindow")
)

func MaximizeWindow(_ fyne.Window) {
	const swMaximize = 3
	if hwnd, _, _ := procGetForeground.Call(); hwnd != 0 {
		procShowWindowMax.Call(hwnd, swMaximize)
	}
}
