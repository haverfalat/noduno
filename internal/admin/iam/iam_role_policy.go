package iam

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (v *iamView) openRoleEditor(r *protocol.Role) {
	b := v.b
	nameE, descE := widget.NewEntry(), widget.NewEntry()
	selected := map[string]bool{}
	if r != nil {
		nameE.SetText(r.Name)
		descE.SetText(r.Description)
		for _, p := range r.Permissions {
			selected[p] = true
		}
	}
	byCat := map[string][]protocol.PermissionDef{}
	catOrder := []string{"Accounts & IAM", "Devices", "Remote Control", "Files", "System Management", "Monitoring & Audit"}
	for _, p := range v.perms {
		byCat[p.Category] = append(byCat[p.Category], p)
	}
	permBox := container.NewVBox()
	for _, cat := range catOrder {
		list := byCat[cat]
		if len(list) == 0 {
			continue
		}
		var checks []*widget.Check
		catGrid := container.NewGridWithColumns(2)
		for _, pd := range list {
			p := pd
			chk := widget.NewCheck(p.Name+" ("+p.ID+")", func(val bool) { selected[p.ID] = val })
			chk.SetChecked(selected[p.ID])
			checks = append(checks, chk)
			catGrid.Add(chk)
		}
		allBtn := widget.NewButton("All", func() {
			for _, c := range checks {
				c.SetChecked(true)
			}
		})
		noneBtn := widget.NewButton("None", func() {
			for _, c := range checks {
				c.SetChecked(false)
			}
		})
		allBtn.Importance, noneBtn.Importance = widget.LowImportance, widget.LowImportance
		permBox.Add(container.NewHBox(ui.Heading(cat), layout.NewSpacer(), allBtn, noneBtn))
		permBox.Add(catGrid)
	}
	body := container.NewBorder(
		widget.NewForm(widget.NewFormItem("Role Name", nameE), widget.NewFormItem("Description", descE)),
		nil, nil, nil,
		container.NewVScroll(permBox),
	)
	dlg := dialog.NewCustomConfirm("Role Editor", "Save Role", "Cancel", body, func(ok bool) {
		if !ok || strings.TrimSpace(nameE.Text) == "" {
			return
		}
		var ps []string
		for k, val := range selected {
			if val {
				ps = append(ps, k)
			}
		}
		payload := protocol.Role{Name: strings.TrimSpace(nameE.Text), Description: descE.Text, Permissions: ps}
		if r != nil {
			payload.ID = r.ID
		}
		var saved protocol.Role
		b.Request("POST", "/iam/roles", payload, &saved, v.reloadAll)
	}, b.Window)
	ui.FitDialog(dlg, b.Window, 760, 560)
	dlg.Show()
}

func (v *iamView) openPolicyEditor(p *protocol.Policy) {
	b := v.b
	nameE, descE, scopeIDE, timeWinE, devGrpE := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
	effSel := widget.NewSelect([]string{"allow", "deny"}, nil)
	effSel.SetSelected("deny")
	scopeSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
	scopeSel.SetSelected("global")
	permIDs := []string{"*"}
	for _, pd := range v.perms {
		permIDs = append(permIDs, pd.ID)
	}
	permSel := widget.NewSelect(permIDs, nil)
	permSel.SetSelected(permIDs[0])
	subTypeSel := widget.NewSelect([]string{"user", "group", "role"}, nil)
	subTypeSel.SetSelected("user")
	subIDE := widget.NewEntry()
	subIDE.SetPlaceHolder("Username, Group ID, or Role ID")
	timeWinE.SetPlaceHolder("Optional UTC window e.g. 08:00-18:00")
	devGrpE.SetPlaceHolder("Optional device group condition")
	enabledChk := widget.NewCheck("Policy Enabled", nil)
	enabledChk.SetChecked(true)
	summary := widget.NewLabel("")

	updateSum := func() {
		summary.SetText(fmt.Sprintf("%s %q on %s (%s) for %s:%s",
			strings.ToUpper(effSel.Selected), permSel.Selected, scopeSel.Selected, scopeIDE.Text, subTypeSel.Selected, subIDE.Text))
	}
	effSel.OnChanged = func(string) { updateSum() }
	permSel.OnChanged = func(string) { updateSum() }
	scopeSel.OnChanged = func(string) { updateSum() }
	subTypeSel.OnChanged = func(string) { updateSum() }
	subIDE.OnChanged = func(string) { updateSum() }

	if p != nil {
		nameE.SetText(p.Name)
		descE.SetText(p.Description)
		effSel.SetSelected(p.Effect)
		scopeSel.SetSelected(p.ScopeType)
		scopeIDE.SetText(p.ScopeID)
		if len(p.Permissions) > 0 {
			permSel.SetSelected(p.Permissions[0])
		}
		timeWinE.SetText(p.Conditions.TimeWindow)
		devGrpE.SetText(p.Conditions.DeviceGroup)
		enabledChk.SetChecked(p.Enabled)
		if len(p.Subjects) > 0 {
			subTypeSel.SetSelected(p.Subjects[0].SubjectType)
			subIDE.SetText(p.Subjects[0].SubjectID)
		}
	}
	updateSum()

	form := widget.NewForm(
		widget.NewFormItem("Policy Name", nameE),
		widget.NewFormItem("Description", descE),
		widget.NewFormItem("Effect", effSel),
		widget.NewFormItem("Permission", permSel),
		widget.NewFormItem("Scope Type", scopeSel),
		widget.NewFormItem("Scope ID", scopeIDE),
		widget.NewFormItem("Device Group Condition", devGrpE),
		widget.NewFormItem("Time Window (UTC)", timeWinE),
		widget.NewFormItem("Bind Subject Type", subTypeSel),
		widget.NewFormItem("Bind Subject ID", subIDE),
		widget.NewFormItem("Status", enabledChk),
		widget.NewFormItem("Summary", summary),
	)
	dlg := dialog.NewCustomConfirm("Policy Editor", "Save Policy", "Cancel", container.NewVScroll(form), func(ok bool) {
		if !ok || strings.TrimSpace(nameE.Text) == "" {
			return
		}
		pol := protocol.Policy{
			Name: strings.TrimSpace(nameE.Text), Description: descE.Text, Effect: effSel.Selected,
			Permissions: []string{permSel.Selected}, ScopeType: scopeSel.Selected, ScopeID: strings.TrimSpace(scopeIDE.Text),
			Conditions: protocol.PolicyCondition{DeviceGroup: strings.TrimSpace(devGrpE.Text), TimeWindow: strings.TrimSpace(timeWinE.Text)},
			Enabled:    enabledChk.Checked, Priority: 100,
		}
		if strings.TrimSpace(subIDE.Text) != "" {
			pol.Subjects = []protocol.PolicySubject{{SubjectType: subTypeSel.Selected, SubjectID: strings.TrimSpace(subIDE.Text)}}
		}
		if p != nil {
			pol.ID = p.ID
		}
		var saved protocol.Policy
		b.Request("POST", "/iam/policies", pol, &saved, v.reloadAll)
	}, b.Window)
	ui.FitDialog(dlg, b.Window, 640, 540)
	dlg.Show()
}
