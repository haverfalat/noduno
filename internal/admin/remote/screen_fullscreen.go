package remote

import (
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (s *screenSession) buildFullscreenButton() *widget.Button {
	var fullActive bool
	var exitFullscreen func()
	var fullBtn *widget.Button
	fullBtn = widget.NewButtonWithIcon("Fullscreen", theme.ViewFullScreenIcon(), func() {
		if fullActive && exitFullscreen != nil {
			exitFullscreen()
			return
		}
		fw := WindowForObject(fullBtn, s.b.Window)
		if fw == nil {
			return
		}
		fullActive = true
		prevContent := fw.Content()
		prevKeyHandler := fw.Canvas().OnTypedKey()
		s.body.Objects = nil
		s.body.Refresh()

		winKeyBtn := widget.NewButton("Win", func() {
			s.send(protocol.ScreenFrame{Kind: "key", Action: "key", Key: string(desktop.KeySuperLeft)})
			fw.Canvas().Focus(s.rc)
		})
		winKeyBtn.Importance = widget.LowImportance
		exitBtn := widget.NewButtonWithIcon("Exit (Esc)", theme.ViewRestoreIcon(), func() {
			if exitFullscreen != nil {
				exitFullscreen()
			}
		})
		exitBtn.Importance = widget.HighImportance

		overlayBar := container.NewHBox(layout.NewSpacer(), winKeyBtn, exitBtn)
		overlay := container.NewVBox(overlayBar, layout.NewSpacer())
		var hideTimer *time.Timer
		var hideMu sync.Mutex
		scheduleHide := func() {
			hideMu.Lock()
			if hideTimer != nil {
				hideTimer.Stop()
			}
			hideTimer = time.AfterFunc(2500*time.Millisecond, func() {
				fyne.Do(func() {
					if fullActive {
						overlayBar.Hide()
					}
				})
			})
			hideMu.Unlock()
		}
		s.rc.OnTopEdge = func(nearTop bool) {
			if nearTop {
				hideMu.Lock()
				if hideTimer != nil {
					hideTimer.Stop()
					hideTimer = nil
				}
				hideMu.Unlock()
				if overlayBar.Hidden {
					overlayBar.Show()
				}
			} else if !overlayBar.Hidden {
				scheduleHide()
			}
		}

		exitFullscreen = func() {
			if !fullActive {
				return
			}
			fullActive = false
			exitFullscreen = nil
			s.rc.OnTopEdge = nil
			hideMu.Lock()
			if hideTimer != nil {
				hideTimer.Stop()
				hideTimer = nil
			}
			hideMu.Unlock()
			fw.SetFullScreen(false)
			fw.SetPadded(true)
			fw.Canvas().SetOnTypedKey(prevKeyHandler)
			s.body.Objects = []fyne.CanvasObject{s.vp}
			s.body.Refresh()
			fw.SetContent(prevContent)
			s.vp.Offset = fyne.Position{}
			s.vp.Refresh()
			s.rc.Refresh()
			s.resizeView()
			fw.Canvas().Focus(s.rc)
		}
		scheduleHide()

		fw.SetPadded(false)
		fw.SetContent(container.NewStack(s.vp, overlay))
		fw.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
			if ev.Name == fyne.KeyEscape && exitFullscreen != nil {
				exitFullscreen()
				return
			}
			if prevKeyHandler != nil {
				prevKeyHandler(ev)
			}
		})
		fw.SetFullScreen(true)
		s.vp.Refresh()
		s.rc.Refresh()
		fw.Canvas().Focus(s.rc)
	})
	s.scope.Add(func() {
		if fullActive && exitFullscreen != nil {
			fyne.Do(func() {
				if exitFullscreen != nil {
					exitFullscreen()
				}
			})
		}
	})
	return fullBtn
}
