package network

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/state"
	"noduno/pkg/protocol"
)

func (b *Handler) openVPNRouteEditor(w state.DeviceContext, existing *protocol.VPNRouteRule, status *widget.Label, reload func()) {
	deviceID := w.Device.ID
	nameE := widget.NewEntry()
	nameE.SetPlaceHolder("e.g. Lab / Campus Subnet")
	cidrE := widget.NewEntry()
	cidrE.SetPlaceHolder("10.0.0.0/16")
	activeChk := widget.NewCheck("Route active", nil)
	activeChk.SetChecked(true)
	adminChk := widget.NewCheck("Activate for local Admin machine (where Admin is open)", nil)

	selectedGroups := make(map[string]bool)
	selectedDevs := make(map[int64]bool)
	var ruleID int64
	title := "Add VPN Route"
	if existing != nil {
		title = "Edit VPN Route"
		ruleID = existing.ID
		nameE.SetText(existing.Name)
		cidrE.SetText(existing.CIDR)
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
		if gName == "" {
			continue
		}
		chk := widget.NewCheck("Group: "+gName, func(v bool) {
			if v {
				selectedGroups[gName] = true
			} else {
				delete(selectedGroups, gName)
			}
		})
		chk.SetChecked(selectedGroups[gName])
		groupChecks.Add(chk)
	}
	if len(groupChecks.Objects) == 0 {
		groupChecks.Add(widget.NewLabel("No device groups defined."))
	}

	devChecks := container.NewVBox()
	for _, dev := range b.Data().Devices {
		if dev.ID == deviceID {
			continue
		}
		d := dev
		chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s)", d.Host, platform(d.OS), d.Group), func(v bool) {
			if v {
				selectedDevs[d.ID] = true
			} else {
				delete(selectedDevs, d.ID)
			}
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
	scopeScroll.SetMinSize(fyne.NewSize(260, 190))

	items := []*widget.FormItem{
		widget.NewFormItem("Route name", nameE),
		widget.NewFormItem("Subnet CIDR", cidrE),
		widget.NewFormItem("", activeChk),
		widget.NewFormItem("", adminChk),
		widget.NewFormItem("Activate for", scopeScroll),
	}
	dialog.ShowForm(title, "Save", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		cidr, err := protocol.ValidateCIDR(strings.TrimSpace(cidrE.Text))
		if err != nil {
			dialog.ShowError(err, w)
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
		payload := protocol.VPNRouteRule{
			ID:                 ruleID,
			Name:               strings.TrimSpace(nameE.Text),
			CIDR:               cidr,
			Active:             activeChk.Checked,
			ActivatedForAdmin:  adminChk.Checked,
			ActivatedByGroups:  actGroups,
			ActivatedByDevices: actIDs,
		}
		var saved protocol.VPNRouteRule
		b.Request("POST", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), payload, &saved, func() {
			status.SetText("Saved VPN route " + saved.CIDR)
			reload()
		})
	}, w)
}
