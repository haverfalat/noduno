package remote

import (
	"encoding/json"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) openSavedTerminalCommands(d protocol.Device, sendFrame func(protocol.TerminalFrame)) {
	win := fyne.CurrentApp().NewWindow("Saved Commands, " + d.Host)
	nameE := widget.NewEntry()
	nameE.SetPlaceHolder("Command preset name")
	cmdE := widget.NewMultiLineEntry()
	cmdE.SetMinRowsVisible(6)
	cmdE.SetPlaceHolder("Enter single or multiline shell script/commands…")
	cmdStatus := widget.NewLabel("Saved per account")

	var presets []protocol.UserPreset
	selIdx := -1
	list := widget.NewList(
		func() int { return len(presets) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < len(presets) {
				o.(*widget.Label).SetText(presets[i].Name)
			}
		},
	)
	list.OnSelected = func(id widget.ListItemID) {
		selIdx = id
		if id >= 0 && id < len(presets) {
			nameE.SetText(presets[id].Name)
			var sc protocol.SavedCommand
			if json.Unmarshal([]byte(presets[id].Payload), &sc) == nil {
				cmdE.SetText(sc.Command)
			}
		}
	}
	reload := func() {
		var items []protocol.UserPreset
		b.Request("GET", "/presets?kind=command", nil, &items, func() {
			presets = items
			selIdx = -1
			list.Refresh()
		})
	}
	saveBtn := widget.NewButtonWithIcon("Save", theme.DocumentSaveIcon(), func() {
		n := strings.TrimSpace(nameE.Text)
		if n == "" || strings.TrimSpace(cmdE.Text) == "" {
			return
		}
		raw, _ := json.Marshal(protocol.SavedCommand{Command: cmdE.Text})
		var saved protocol.UserPreset
		b.Request("POST", "/presets", protocol.UserPreset{Kind: "command", Name: n, Payload: string(raw)}, &saved, func() {
			cmdStatus.SetText("Saved command: " + saved.Name)
			reload()
		})
	})
	delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if selIdx < 0 || selIdx >= len(presets) {
			return
		}
		id := presets[selIdx].ID
		b.Request("DELETE", fmt.Sprintf("/presets/%d", id), nil, nil, func() {
			cmdStatus.SetText("Deleted")
			reload()
		})
	})
	runBtn := ui.Primary("Run in Terminal", theme.MediaPlayIcon(), func() {
		txt := cmdE.Text
		if strings.TrimSpace(txt) == "" {
			return
		}
		if !strings.HasSuffix(txt, "\n") {
			txt += "\n"
		}
		sendFrame(protocol.TerminalFrame{Kind: "input", Data: []byte(txt)})
		cmdStatus.SetText("Sent to active terminal")
	})
	left := container.NewBorder(container.NewHBox(ui.Heading("Saved Commands"), layout.NewSpacer(), delBtn), nil, nil, nil, list)
	right := container.NewBorder(nameE, container.NewVBox(container.NewHBox(saveBtn, layout.NewSpacer(), runBtn), cmdStatus), nil, nil, cmdE)
	split := container.NewHSplit(left, right)
	split.Offset = 0.32
	win.SetContent(container.NewPadded(split))
	win.Resize(fyne.NewSize(720, 440))
	win.Show()
	reload()
}
