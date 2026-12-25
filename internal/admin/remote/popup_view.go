package remote

import (
	"encoding/json"
	"fmt"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) sysMgmtCallTimeout(deviceID int64, req protocol.SysMgmtFrame, timeout time.Duration) (protocol.SysMgmtFrame, error) {
	stream, err := b.API.OpenSession(deviceID, "sysmgmt")
	if err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	defer stream.Close()
	req.ID = protocol.NewID()
	_ = stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := stream.WriteJSON(req); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	_ = stream.SetReadDeadline(time.Now().Add(timeout))
	var resp protocol.SysMgmtFrame
	if err := stream.ReadJSON(&resp); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	if resp.Error != "" {
		return resp, fmt.Errorf("%s", resp.Error)
	}
	return resp, nil
}

func (b *Handler) popupView(w state.DeviceContext) fyne.CanvasObject {
	presetName := widget.NewEntry()
	presetName.SetPlaceHolder("Preset name (e.g. Lab Reboot Warning)")
	titleEntry := widget.NewEntry()
	titleEntry.SetText("IT Support Notice")
	msgEntry := widget.NewMultiLineEntry()
	msgEntry.SetMinRowsVisible(4)
	msgEntry.SetPlaceHolder("Message shown to the device user…")
	iconSelect := widget.NewSelect([]string{"info", "warning", "error", "question", "none"}, nil)
	iconSelect.SetSelected("info")
	buttonsEntry := widget.NewEntry()
	buttonsEntry.SetText("OK, Cancel")
	linkTextEntry := widget.NewEntry()
	linkTextEntry.SetPlaceHolder("Optional clickable link text (e.g. Open Helpdesk)")
	linkURLEntry := widget.NewEntry()
	linkURLEntry.SetPlaceHolder("https://...")
	actionURLEntry := widget.NewEntry()
	actionURLEntry.SetPlaceHolder("Optional URL to open when OK / first button is clicked")
	timeoutEntry := widget.NewEntry()
	timeoutEntry.SetText("0")
	inputCheck := widget.NewCheck("Include text input reply field", nil)
	status := widget.NewLabel("Configure a popup or load a saved preset.")

	buildReq := func() protocol.PopupRequest {
		var btns []string
		for _, part := range strings.Split(buttonsEntry.Text, ",") {
			if t := strings.TrimSpace(part); t != "" {
				btns = append(btns, t)
			}
		}
		if len(btns) == 0 {
			btns = []string{"OK"}
		}
		to, _ := strconv.Atoi(strings.TrimSpace(timeoutEntry.Text))
		return protocol.PopupRequest{
			Title:       titleEntry.Text,
			Message:     msgEntry.Text,
			Icon:        iconSelect.Selected,
			Buttons:     btns,
			LinkText:    linkTextEntry.Text,
			LinkURL:     linkURLEntry.Text,
			ActionURL:   actionURLEntry.Text,
			TimeoutSec:  to,
			InputPrompt: inputCheck.Checked,
		}
	}

	applyReq := func(r protocol.PopupRequest) {
		titleEntry.SetText(r.Title)
		msgEntry.SetText(r.Message)
		if r.Icon != "" {
			iconSelect.SetSelected(r.Icon)
		}
		buttonsEntry.SetText(strings.Join(r.Buttons, ", "))
		linkTextEntry.SetText(r.LinkText)
		linkURLEntry.SetText(r.LinkURL)
		actionURLEntry.SetText(r.ActionURL)
		timeoutEntry.SetText(strconv.Itoa(r.TimeoutSec))
		inputCheck.SetChecked(r.InputPrompt)
	}

	var presets []protocol.UserPreset
	selectedPresetIdx := -1
	presetList := widget.NewList(
		func() int { return len(presets) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < len(presets) {
				o.(*widget.Label).SetText(presets[i].Name)
			}
		},
	)
	presetList.OnSelected = func(id widget.ListItemID) {
		selectedPresetIdx = id
		if id >= 0 && id < len(presets) {
			presetName.SetText(presets[id].Name)
			var req protocol.PopupRequest
			if json.Unmarshal([]byte(presets[id].Payload), &req) == nil {
				applyReq(req)
				status.SetText("Loaded preset: " + presets[id].Name)
			}
		}
	}

	loadPresets := func() {
		var items []protocol.UserPreset
		b.Request("GET", "/presets?kind=popup", nil, &items, func() {
			presets = items
			selectedPresetIdx = -1
			presetList.Refresh()
		})
	}

	savePresetBtn := widget.NewButtonWithIcon("Save Preset", theme.DocumentSaveIcon(), func() {
		name := strings.TrimSpace(presetName.Text)
		if name == "" {
			dialog.ShowInformation("Preset name", "Enter a preset name first.", w)
			return
		}
		raw, _ := json.Marshal(buildReq())
		var saved protocol.UserPreset
		b.Request("POST", "/presets", protocol.UserPreset{Kind: "popup", Name: name, Payload: string(raw)}, &saved, func() {
			status.SetText("Saved preset: " + saved.Name)
			loadPresets()
		})
	})

	delPresetBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if selectedPresetIdx < 0 || selectedPresetIdx >= len(presets) {
			return
		}
		id := presets[selectedPresetIdx].ID
		b.Request("DELETE", fmt.Sprintf("/presets/%d", id), nil, nil, func() {
			status.SetText("Preset deleted")
			loadPresets()
		})
	})

	sendBtn := ui.Primary("Send Popup to "+w.Device.Host, theme.MailSendIcon(), func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		req := buildReq()
		status.SetText("Popup sent, Waiting for device user response…")
		go func() {
			resp, err := b.SysMgmtCallTimeout(w.Device.ID, protocol.SysMgmtFrame{Op: "ui.popup", Popup: &req}, 5*time.Minute)
			fyne.Do(func() {
				if err != nil {
					status.SetText("Popup error: " + err.Error())
					return
				}
				if resp.PopupRes != nil {
					msg := fmt.Sprintf("Response: clicked %q", resp.PopupRes.Clicked)
					if resp.PopupRes.Input != "" {
						msg += fmt.Sprintf(", reply: %q", resp.PopupRes.Input)
					}
					if resp.PopupRes.OpenedLink {
						msg += ", opened link"
					}
					status.SetText(msg)
				} else {
					status.SetText("Popup closed")
				}
			})
		}()
	})

	form := widget.NewForm(
		widget.NewFormItem("Preset Name", presetName),
		widget.NewFormItem("Title", titleEntry),
		widget.NewFormItem("Message", msgEntry),
		widget.NewFormItem("Icon", iconSelect),
		widget.NewFormItem("Buttons", buttonsEntry),
		widget.NewFormItem("Link Label", linkTextEntry),
		widget.NewFormItem("Link URL", linkURLEntry),
		widget.NewFormItem("Action URL (on OK)", actionURLEntry),
		widget.NewFormItem("Timeout (sec, 0=none)", timeoutEntry),
		widget.NewFormItem("Input Reply", inputCheck),
	)

	left := container.NewBorder(
		container.NewHBox(ui.Heading("Saved Presets"), layout.NewSpacer(), delPresetBtn),
		nil, nil, nil,
		presetList,
	)
	right := container.NewBorder(
		nil,
		container.NewVBox(container.NewHBox(savePresetBtn, layout.NewSpacer(), sendBtn), status),
		nil, nil,
		container.NewVScroll(form),
	)
	split := container.NewHSplit(left, right)
	split.Offset = 0.28
	loadPresets()
	return container.NewPadded(split)
}
