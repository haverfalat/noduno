package remote

import (
	"encoding/json"
	"fmt"
	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/ui"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"noduno/pkg/protocol"
)

func (b *Handler) showWebsites(parent fyne.Window) {
	b.showWebsitesFor(parent, b.TargetDevices())
}

func (b *Handler) showWebsitesFor(parent fyne.Window, initial []protocol.Device) {
	if parent == nil {
		parent = b.Window
	}
	targetUI, resolveTargets := b.buildTargetPicker(initial, true)

	name, address := widget.NewEntry(), widget.NewEntry()
	address.SetPlaceHolder("https://")
	autoOpenCheck := widget.NewCheck("Open immediately on target (skip user prompt)", nil)
	var presets []protocol.UserPreset
	var selected int64
	status := widget.NewLabel("")
	remove := widget.NewButton("Remove preset", nil)
	remove.Disable()
	list := widget.NewList(func() int { return len(presets) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, row fyne.CanvasObject) {
			row.(*widget.Label).SetText(presets[id].Name)
		})
	list.OnSelected = func(id widget.ListItemID) {
		preset := presets[id]
		var raw string
		if err := json.Unmarshal([]byte(preset.Payload), &raw); err != nil {
			dialog.ShowError(err, parent)
			return
		}
		selected = preset.ID
		name.SetText(preset.Name)
		address.SetText(raw)
		remove.Enable()
	}
	refresh := func() {
		var items []protocol.UserPreset
		b.Request("GET", "/presets?kind=website", nil, &items, func() {
			list.UnselectAll()
			remove.Disable()
			selected = 0
			presets = items
			list.Refresh()
		})
	}
	save := widget.NewButton("Save preset", func() {
		u, err := protocol.WebsiteURL(address.Text)
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		title := strings.TrimSpace(name.Text)
		if title == "" {
			dialog.ShowInformation("Preset name", "Enter a name to save this website.", parent)
			return
		}
		raw, _ := json.Marshal(u.String())
		b.Request("POST", "/presets", protocol.UserPreset{Kind: "website", Name: title, Payload: string(raw)}, nil, refresh)
	})
	remove.OnTapped = func() {
		id := selected
		if id == 0 {
			return
		}
		dialog.ShowConfirm("Remove website preset", "Remove the selected preset?", func(ok bool) {
			if ok {
				b.Request("DELETE", fmt.Sprintf("/presets/%d", id), nil, nil, refresh)
			}
		}, parent)
	}
	open := widget.NewButton("Open locally", func() {
		u, err := protocol.WebsiteURL(address.Text)
		if err == nil {
			err = adminplatform.OpenWebsite(u)
		}
		if err != nil {
			dialog.ShowError(err, parent)
		}
	})
	send := widget.NewButton("Send link to targets", func() {
		u, err := protocol.WebsiteURL(address.Text)
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		var targets []protocol.Device
		for _, d := range resolveTargets() {
			if d.Online && b.Available(d, "sysmgmt") && b.CanManageDevice(d) {
				targets = append(targets, d)
			}
		}
		if len(targets) == 0 {
			dialog.ShowInformation("No eligible targets", "Select at least one online device that supports system popups.", parent)
			return
		}
		prompt := fmt.Sprintf("Show this website link on %d device(s)?", len(targets))
		if len(targets) == 1 {
			prompt = "Show this website link on " + targets[0].Host + "?"
		}
		dialog.ShowConfirm("Send website", prompt, func(ok bool) {
			if !ok {
				return
			}
			status.SetText(fmt.Sprintf("Sending to %d device(s)...", len(targets)))
			go func() {
				var sent, opened, failed int
				for _, dev := range targets {
					resp, err := b.SysMgmtCallTimeout(dev.ID, protocol.SysMgmtFrame{
						Op: "ui.popup",
						Popup: &protocol.PopupRequest{
							Title: "Open website", Message: "Your administrator sent a link to " + u.Host + ".",
							LinkText: "Open website", LinkURL: u.String(), Buttons: []string{"Dismiss"}, TimeoutSec: 60,
							AutoOpen: autoOpenCheck.Checked,
						},
					}, 75*time.Second)
					if err != nil {
						failed++
						continue
					}
					sent++
					if resp.PopupRes != nil && resp.PopupRes.OpenedLink {
						opened++
					}
				}
				fyne.Do(func() {
					status.SetText(fmt.Sprintf("Done: %d sent, %d opened, %d failed.", sent, opened, failed))
				})
			}()
		}, parent)
	})
	send.Importance = widget.HighImportance
	form := widget.NewForm(widget.NewFormItem("Preset name", name), widget.NewFormItem("Website address", address))
	topSection := container.NewVBox(targetUI, widget.NewSeparator(), form, autoOpenCheck)
	buttons := container.NewHBox(send, open, save, remove)
	body := container.NewBorder(topSection, container.NewVBox(container.NewHScroll(buttons), status), nil, nil, list)
	view := dialog.NewCustom("Websites", "Close", body, parent)
	ui.FitDialog(view, parent, 680, 560)
	refresh()
	view.Show()
}
