package iam

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (v *iamView) openGroupEditor(g *protocol.AccountGroup) {
	b := v.b
	nameE, descE := widget.NewEntry(), widget.NewEntry()
	parentOpts := []string{"None (top level)"}
	parentMap := map[string]int64{}
	for _, og := range v.groups {
		if g != nil && og.ID == g.ID {
			continue
		}
		parentOpts = append(parentOpts, og.Name)
		parentMap[og.Name] = og.ID
	}
	parentSel := widget.NewSelect(parentOpts, nil)
	parentSel.SetSelected(parentOpts[0])
	if g != nil {
		nameE.SetText(g.Name)
		descE.SetText(g.Description)
		if g.ParentName != "" {
			parentSel.SetSelected(g.ParentName)
		}
	}
	items := []*widget.FormItem{
		widget.NewFormItem("Group Name", nameE),
		widget.NewFormItem("Description", descE),
		widget.NewFormItem("Parent Group (optional)", parentSel),
	}
	if g == nil {
		dialog.ShowForm("New Account Group", "Create", "Cancel", items, func(ok bool) {
			if !ok || strings.TrimSpace(nameE.Text) == "" {
				return
			}
			payload := protocol.AccountGroup{Name: strings.TrimSpace(nameE.Text), Description: descE.Text}
			if pid, exists := parentMap[parentSel.Selected]; exists {
				payload.ParentID = &pid
			}
			var saved protocol.AccountGroup
			b.Request("POST", "/iam/groups", payload, &saved, v.reloadAll)
		}, b.Window)
		return
	}

	memberSet := map[string]bool{}
	for _, m := range g.Members {
		memberSet[m] = true
	}
	memberChecks := container.NewVBox()
	for _, acct := range v.accounts {
		u := acct.Username
		chk := widget.NewCheck(u, func(on bool) {
			if on {
				b.Request("POST", fmt.Sprintf("/iam/groups/%d/members", g.ID), map[string]string{"Username": u}, nil, v.reloadAll)
			} else {
				b.Request("DELETE", fmt.Sprintf("/iam/groups/%d/members/%s", g.ID, u), nil, nil, v.reloadAll)
			}
		})
		chk.SetChecked(memberSet[u])
		memberChecks.Add(chk)
	}

	var roleNames []string
	roleIDByName := map[string]int64{}
	for _, r := range v.roles {
		roleNames = append(roleNames, r.Name)
		roleIDByName[r.Name] = r.ID
	}
	gRoleSel := widget.NewSelect(roleNames, nil)
	if len(roleNames) > 0 {
		gRoleSel.SetSelected(roleNames[0])
	}
	gScopeSel := widget.NewSelect([]string{"global", "device_group"}, nil)
	gScopeSel.SetSelected("global")
	gTargetSel := widget.NewSelect([]string{"(All / Global)"}, nil)
	gTargetSel.SetSelected("(All / Global)")
	gTargetSel.Disable()
	gScopeSel.OnChanged = func(st string) {
		if st == "device_group" {
			var opts []string
			for _, dg := range b.Data().Groups {
				opts = append(opts, dg.Name)
			}
			if len(opts) == 0 {
				opts = []string{"(No device groups)"}
			}
			gTargetSel.Options = opts
			gTargetSel.SetSelected(opts[0])
			gTargetSel.Enable()
		} else {
			gTargetSel.Options = []string{"(All / Global)"}
			gTargetSel.SetSelected("(All / Global)")
			gTargetSel.Disable()
		}
	}
	var curRoleLabels []string
	for _, r := range g.Roles {
		sc := r.ScopeType
		if r.ScopeID != "" {
			sc += ":" + r.ScopeID
		}
		curRoleLabels = append(curRoleLabels, r.RoleName+" ("+sc+")")
	}
	labelText := "none"
	if len(curRoleLabels) > 0 {
		labelText = strings.Join(curRoleLabels, ", ")
	}
	curRolesLbl := widget.NewLabel("Assigned roles: " + labelText)
	curRolesLbl.Wrapping = fyne.TextWrapWord

	assignGrpRoleBtn := ui.Primary("Assign Role to Group", theme.ContentAddIcon(), func() {
		rid := roleIDByName[gRoleSel.Selected]
		if rid == 0 {
			return
		}
		sid := ""
		if gScopeSel.Selected == "device_group" && gTargetSel.Selected != "(No device groups)" {
			sid = gTargetSel.Selected
		}
		b.Request("POST", fmt.Sprintf("/iam/groups/%d/roles", g.ID), protocol.RoleAssignment{
			RoleID: rid, ScopeType: gScopeSel.Selected, ScopeID: sid,
		}, nil, func() {
			v.reloadAll()
			curRoleLabels = append(curRoleLabels, gRoleSel.Selected+" ("+gScopeSel.Selected+":"+sid+")")
			curRolesLbl.SetText("Assigned roles: " + strings.Join(curRoleLabels, ", "))
		})
	})

	saveGrpBtn := ui.Primary("Save Details", theme.ConfirmIcon(), func() {
		if strings.TrimSpace(nameE.Text) == "" {
			return
		}
		payload := protocol.AccountGroup{ID: g.ID, Name: strings.TrimSpace(nameE.Text), Description: descE.Text}
		if pid, exists := parentMap[parentSel.Selected]; exists {
			payload.ParentID = &pid
		}
		var saved protocol.AccountGroup
		b.Request("POST", "/iam/groups", payload, &saved, v.reloadAll)
	})

	grpTabs := container.NewAppTabs(
		container.NewTabItem("Members", container.NewVScroll(memberChecks)),
		container.NewTabItem("Group Roles", container.NewVScroll(container.NewVBox(
			curRolesLbl,
			widget.NewSeparator(),
			container.NewGridWithColumns(2, gRoleSel, gScopeSel),
			container.NewBorder(nil, nil, nil, assignGrpRoleBtn, gTargetSel),
		))),
		container.NewTabItem("Settings", container.NewVScroll(container.NewVBox(
			widget.NewForm(items...),
			container.NewHBox(saveGrpBtn),
		))),
	)
	dlg := dialog.NewCustom("Account Group: "+g.Name, "Close", grpTabs, b.Window)
	ui.FitDialog(dlg, b.Window, 640, 480)
	dlg.Show()
}
