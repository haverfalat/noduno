package sysmgmt

import (
	"encoding/json"
	"fmt"
	"net/url"
	adminfiles "noduno/internal/admin/files"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) clipboardView(w state.DeviceContext) fyne.CanvasObject {
	status := widget.NewLabel("Clipboard access is explicit and audited (raw clipboard text is never logged).")
	meta := widget.NewLabel("Status: Idle, Format: none, Size: 0 B")
	editor := widget.NewMultiLineEntry()
	editor.SetMinRowsVisible(8)
	editor.SetPlaceHolder("Retrieved remote clipboard text or text to send to the remote clipboard…")

	retrieve := func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Retrieving remote clipboard…")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "clip.get"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				if resp.Clipboard != nil {
					c := resp.Clipboard
					editor.SetText(c.Text)
					trunc := ""
					if c.Truncated {
						trunc = " (truncated)"
					}
					meta.SetText(fmt.Sprintf("Format: %s, Size: %s%s, Updated: %s", c.Format, adminfiles.TransferSize(int64(c.ByteSize)), trunc, time.Now().Format("15:04:05")))
					status.SetText("Retrieved remote clipboard")
				}
			})
		}()
	}

	setRemote := func(text string) {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Updating remote clipboard…")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "clip.set", ClipText: text})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				if resp.Clipboard != nil {
					meta.SetText(fmt.Sprintf("Format: %s, Size: %s, Updated: %s", resp.Clipboard.Format, adminfiles.TransferSize(int64(resp.Clipboard.ByteSize)), time.Now().Format("15:04:05")))
				}
				status.SetText("Remote clipboard updated")
			})
		}()
	}

	clearRemote := func() {
		dialog.ShowConfirm("Clear Clipboard", "Clear the remote clipboard on "+w.Device.Host+"?", func(ok bool) {
			if !ok {
				return
			}
			go func() {
				_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "clip.clear"})
				fyne.Do(func() {
					if err != nil {
						status.SetText("Error: " + err.Error())
						return
					}
					editor.SetText("")
					meta.SetText("Format: empty, Size: 0 B, Cleared " + time.Now().Format("15:04:05"))
					status.SetText("Remote clipboard cleared")
				})
			}()
		}, w)
	}

	var syncStop chan struct{}
	syncCheck := widget.NewCheck("Live Sync (poll every 3s)", func(on bool) {
		if !on {
			if syncStop != nil {
				close(syncStop)
				syncStop = nil
			}
			status.SetText("Live clipboard sync disabled")
			return
		}
		syncStop = make(chan struct{})
		stop := syncStop
		w.AddOnClose(func() {
			select {
			case <-stop:
			default:
				close(stop)
			}
		})
		status.SetText("Live clipboard sync active")
		go func() {
			tick := time.NewTicker(3 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					fyne.Do(retrieve)
				}
			}
		}()
	})

	bar := container.NewHBox(
		ui.Primary("Retrieve", theme.DownloadIcon(), retrieve),
		widget.NewButtonWithIcon("Set Remote", theme.UploadIcon(), func() { setRemote(editor.Text) }),
		widget.NewButtonWithIcon("Send Local Clipboard", theme.ContentPasteIcon(), func() {
			local := fyne.CurrentApp().Clipboard().Content()
			editor.SetText(local)
			setRemote(local)
		}),
		widget.NewButtonWithIcon("Copy Locally", theme.ContentCopyIcon(), func() {
			fyne.CurrentApp().Clipboard().SetContent(editor.Text)
			status.SetText("Copied to local clipboard")
		}),
		widget.NewButtonWithIcon("Clear", theme.DeleteIcon(), clearRemote),
		syncCheck,
	)

	return container.NewPadded(container.NewBorder(
		container.NewVBox(ui.Heading("Clipboard Management, "+w.Device.Host), container.NewHScroll(bar), meta),
		status, nil, nil, editor,
	))
}

func (b *Handler) locationView(w state.DeviceContext) fyne.CanvasObject {
	status := widget.NewLabel("Location is retrieved only on explicit request (never polled continuously in background).")
	body := container.NewVBox(widget.NewLabel("Click Refresh Location to request authorized device location."))
	var lastLoc *protocol.LocationInfo

	copyBtn := widget.NewButtonWithIcon("Copy Coordinates", theme.ContentCopyIcon(), func() {
		if lastLoc == nil || !lastLoc.Available {
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(fmt.Sprintf("%.6f, %.6f", lastLoc.Latitude, lastLoc.Longitude))
		status.SetText("Coordinates copied to clipboard")
	})
	copyBtn.Disable()

	copyJSONBtn := widget.NewButtonWithIcon("Copy JSON", theme.DocumentIcon(), func() {
		if lastLoc == nil {
			return
		}
		if raw, err := json.MarshalIndent(lastLoc, "", "  "); err == nil {
			fyne.CurrentApp().Clipboard().SetContent(string(raw))
			status.SetText("Structured location JSON copied")
		}
	})
	copyJSONBtn.Disable()

	mapBtn := widget.NewButtonWithIcon("Open in Maps", theme.SearchIcon(), func() {
		if lastLoc == nil || !lastLoc.Available {
			return
		}
		u, err := url.Parse(fmt.Sprintf("https://www.openstreetmap.org/?mlat=%.6f&mlon=%.6f#map=13/%.6f/%.6f",
			lastLoc.Latitude, lastLoc.Longitude, lastLoc.Latitude, lastLoc.Longitude))
		if err == nil {
			_ = fyne.CurrentApp().OpenURL(u)
		}
	})
	mapBtn.Disable()

	refresh := func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Requesting device location…")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "loc.get"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				loc := resp.Location
				lastLoc = loc
				if loc == nil || !loc.Available {
					msg := "Location unavailable"
					if loc != nil && loc.Error != "" {
						msg = loc.Error
					}
					body.Objects = []fyne.CanvasObject{ui.Facts("Location Status", "Availability", "Unavailable", "Source", "unavailable", "Details", msg)}
					body.Refresh()
					copyBtn.Disable()
					copyJSONBtn.Disable()
					mapBtn.Disable()
					status.SetText("Location unavailable")
					return
				}
				srcLabel := loc.Source
				switch loc.Source {
				case "gps":
					srcLabel = "Precise GPS / GNSS"
				case "network":
					srcLabel = "Native OS Network / Wi-Fi Location"
				case "ip_approximate":
					srcLabel = "Approximate IP Geolocation (NOT GPS)"
				}
				body.Objects = []fyne.CanvasObject{
					ui.Facts("Device Location",
						"Source", srcLabel,
						"Provider", loc.Provider,
						"Coordinates", fmt.Sprintf("%.6f, %.6f", loc.Latitude, loc.Longitude),
						"Horizontal Accuracy", fmt.Sprintf("±%.1f m", loc.AccuracyM),
						"Altitude", fmt.Sprintf("%.1f m", loc.AltitudeM),
						"Speed / Heading", fmt.Sprintf("%.1f m/s, %.0f°", loc.SpeedMS, loc.Heading),
						"Timestamp (UTC)", loc.Timestamp,
						"Permission", loc.PermissionStatus,
					),
				}
				body.Refresh()
				copyBtn.Enable()
				copyJSONBtn.Enable()
				mapBtn.Enable()
				status.SetText("Location retrieved (" + loc.Source + ") at " + time.Now().Format("15:04:05"))
			})
		}()
	}

	top := container.NewHBox(
		ui.Heading("Location, "+w.Device.Host),
		layout.NewSpacer(),
		ui.Primary("Refresh Location", theme.ViewRefreshIcon(), refresh),
		copyBtn,
		copyJSONBtn,
		mapBtn,
	)
	return container.NewPadded(container.NewBorder(top, status, nil, nil, container.NewVScroll(body)))
}
