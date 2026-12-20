//go:build (!darwin || !cgo) && !windows

package main

import "fyne.io/fyne/v2"

func maximizeWindow(w fyne.Window) {
	if w != nil {
		w.Resize(fyne.NewSize(1280, 780))
		w.CenterOnScreen()
	}
}
