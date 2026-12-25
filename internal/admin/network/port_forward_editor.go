package network

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/state"
	"noduno/pkg/protocol"
)

func (b *Handler) openPortForwardEditor(w state.DeviceContext, existing *protocol.PortForwardRule, status *widget.Label, reload func(), stopRuleListener func(int64)) {
	deviceID := w.Device.ID
	nameE := widget.NewEntry()
	nameE.SetPlaceHolder("e.g. Web Console or RDP")
	localE := widget.NewEntry()
	localE.SetText("0")
	hostE := widget.NewEntry()
	hostE.SetText("127.0.0.1")
	portE := widget.NewEntry()
	portE.SetPlaceHolder("8080")
	activeChk := widget.NewCheck("Activate immediately", nil)
	activeChk.SetChecked(true)
	adminChk := widget.NewCheck("Activate on this Admin (Local)", nil)
	adminChk.SetChecked(true)

	selectedGroups := map[string]bool{}
	selectedDevs := map[int64]bool{}

	title := "Add Port Forward Rule"
	var ruleID int64
	if existing != nil {
		title = "Edit Port Forward Rule"
		ruleID = existing.ID
		nameE.SetText(existing.Name)
		localE.SetText(strconv.Itoa(existing.LocalPort))
		hostE.SetText(existing.RemoteHost)
		portE.SetText(strconv.Itoa(existing.RemotePort))
		activeChk.SetChecked(existing.Active)
		adminChk.SetChecked(existing.ActivatedForAdmin)
		for _, g := range existing.ActivatedByGroups {
			selectedGroups[g] = true
		}
		for _, id := range existing.ActivatedByDevices {
			selectedDevs[id] = true
		}
	}

	groupChecks := container.NewVBox()
	for _, grp := range b.Data().Groups {
		gName := grp.Name
		chk := widget.NewCheck(gName, func(on bool) {
			selectedGroups[gName] = on
		})
		chk.SetChecked(selectedGroups[gName])
		groupChecks.Add(chk)
	}
	if len(groupChecks.Objects) == 0 {
		groupChecks.Add(widget.NewLabel("No device groups available."))
	}

	devChecks := container.NewVBox()
	for _, dev := range b.Data().Devices {
		if dev.ID == deviceID {
			continue
		}
		d := dev
		chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s)", d.Host, d.Group, platform(d.OS)), func(on bool) {
			selectedDevs[d.ID] = on
		})
		chk.SetChecked(selectedDevs[d.ID])
		devChecks.Add(chk)
	}
	if len(devChecks.Objects) == 0 {
		devChecks.Add(widget.NewLabel("No other devices enrolled yet."))
	}

	scopeBox := container.NewVBox(
		widget.NewLabel("Device Groups"),
		groupChecks,
		widget.NewSeparator(),
		widget.NewLabel("Specific Computers"),
		devChecks,
	)
	scopeScroll := container.NewVScroll(scopeBox)
	scopeScroll.SetMinSize(fyne.NewSize(260, 170))

	items := []*widget.FormItem{
		widget.NewFormItem("Name", nameE),
		widget.NewFormItem("Local port (0 = auto)", localE),
		widget.NewFormItem("Remote host", hostE),
		widget.NewFormItem("Remote port", portE),
		widget.NewFormItem("", activeChk),
		widget.NewFormItem("", adminChk),
		widget.NewFormItem("Activate for", scopeScroll),
	}
	dialog.ShowForm(title, "Save", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		lp, err := strconv.Atoi(strings.TrimSpace(localE.Text))
		if err != nil || lp < 0 || lp > 65535 {
			dialog.ShowError(fmt.Errorf("local port must be 0..65535"), w)
			return
		}
		rp, err := strconv.Atoi(strings.TrimSpace(portE.Text))
		if err != nil || rp < 1 || rp > 65535 {
			dialog.ShowError(fmt.Errorf("remote port must be 1..65535"), w)
			return
		}
		var actGroups []string
		for g, on := range selectedGroups {
			if on {
				actGroups = append(actGroups, g)
			}
		}
		var actIDs []int64
		for id, on := range selectedDevs {
			if on {
				actIDs = append(actIDs, id)
			}
		}
		payload := protocol.PortForwardRule{
			ID:                 ruleID,
			Name:               strings.TrimSpace(nameE.Text),
			LocalPort:          lp,
			RemoteHost:         strings.TrimSpace(hostE.Text),
			RemotePort:         rp,
			Active:             activeChk.Checked,
			ActivatedForAdmin:  adminChk.Checked,
			ActivatedByGroups:  actGroups,
			ActivatedByDevices: actIDs,
		}
		var saved protocol.PortForwardRule
		b.Request("POST", fmt.Sprintf("/devices/%d/port-forwards", deviceID), payload, &saved, func() {
			stopRuleListener(saved.ID)
			status.SetText("Saved rule " + saved.Name)
			reload()
		})
	}, w)
}
