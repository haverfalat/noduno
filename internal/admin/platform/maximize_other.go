//go:build (!darwin || !cgo) && !windows

package platform

import "fyne.io/fyne/v2"

func MaximizeWindow(w fyne.Window) {
	if w != nil {
		w.Resize(fyne.NewSize(1280, 780))
		w.CenterOnScreen()
	}
}
