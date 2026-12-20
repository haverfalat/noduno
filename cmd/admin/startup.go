package main

import (
	"context"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/client"
)

func startup(w fyne.Window) {
	started := time.Now()
	title := canvas.NewText("Noduno", theme.Color(theme.ColorNamePrimary))
	title.TextSize = 34
	title.TextStyle.Bold = true
	title.Alignment = fyne.TextAlignCenter
	status := widget.NewLabelWithStyle("Connecting to server…", fyne.TextAlignCenter, fyne.TextStyle{})
	spinner := widget.NewActivity()
	spinner.Start()
	panel := container.NewVBox(
		title,
		container.NewCenter(container.NewGridWrap(fyne.NewSize(36, 36), spinner)),
		status,
	)
	w.SetContent(container.NewCenter(panel))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	closed := false
	w.SetOnClosed(func() { closed = true; cancel(); spinner.Stop() })
	server := browserServer()
	if server == "" {
		server = fyne.CurrentApp().Preferences().StringWithFallback("server", client.Local)
	}
	go func() {
		err := (client.Client{Server: server}).DoContext(ctx, "GET", "/inventory", nil, nil)
		cancel()
		fyne.Do(func() {
			if closed {
				return
			}
			if err == nil || err == client.Unauthorized {
				status.SetText("Ready")
			} else {
				status.SetText("Server unavailable, You can change it at sign-in")
			}
		})
		// Keep the startup screen visible briefly, independently of server speed.
		if remaining := 300*time.Millisecond - time.Since(started); remaining > 0 {
			time.Sleep(remaining)
		}
		fyne.Do(func() {
			if closed {
				return
			}
			spinner.Stop()
			w.SetOnClosed(nil)
			login(w)
		})
	}()
}
