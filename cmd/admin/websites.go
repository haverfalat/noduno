package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/protocol"
)

func (b *dashboard) showWebsites(parent fyne.Window) {
	name, address := widget.NewEntry(), widget.NewEntry()
	address.SetPlaceHolder("https://")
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
		b.request("GET", "/presets?kind=website", nil, &items, func() {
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
		b.request("POST", "/presets", protocol.UserPreset{Kind: "website", Name: title, Payload: string(raw)}, nil, refresh)
	})
	remove.OnTapped = func() {
		id := selected
		if id == 0 {
			return
		}
		dialog.ShowConfirm("Remove website preset", "Remove the selected preset?", func(ok bool) {
			if ok {
				b.request("DELETE", fmt.Sprintf("/presets/%d", id), nil, nil, refresh)
			}
		}, parent)
	}
	open := widget.NewButton("Open website", func() {
		u, err := protocol.WebsiteURL(address.Text)
		if err == nil {
			err = openWebsite(u)
		}
		if err != nil {
			dialog.ShowError(err, parent)
		}
	})
	open.Importance = widget.HighImportance
	device, hasDevice := b.selected()
	send := widget.NewButton("Send link to device", func() {
		u, err := protocol.WebsiteURL(address.Text)
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		sendWebsite := func(ok bool) {
			if !ok {
				return
			}
			status.SetText("Waiting for " + device.Host)
			go func() {
				resp, err := b.sysMgmtCallTimeout(device.ID, protocol.SysMgmtFrame{
					Op: "ui.popup",
					Popup: &protocol.PopupRequest{
						Title: "Open website", Message: "Your administrator sent a link to " + u.Host + ".",
						LinkText: "Open website", LinkURL: u.String(), Buttons: []string{"Dismiss"}, TimeoutSec: 60,
					},
				}, 75*time.Second)
				fyne.Do(func() {
					switch {
					case err != nil:
						status.SetText(err.Error())
					case resp.PopupRes != nil && resp.PopupRes.OpenedLink:
						status.SetText("The device user opened the website.")
					default:
						status.SetText("The device user did not open the website.")
					}
				})
			}()
		}
		dialog.ShowConfirm("Send website", "Show this website link on "+device.Host+"?", sendWebsite, parent)
	})
	if !hasDevice || !device.Online || !b.available(device, "sysmgmt") || !b.canManageDevice(device) {
		send.Disable()
	}
	form := widget.NewForm(widget.NewFormItem("Preset name", name), widget.NewFormItem("Website address", address))
	buttons := container.NewHBox(open, save, remove, send)
	body := container.NewBorder(form, container.NewVBox(container.NewHScroll(buttons), status), nil, nil, list)
	view := dialog.NewCustom("Websites", "Close", body, parent)
	view.Resize(fyne.NewSize(640, 380))
	refresh()
	view.Show()
}
