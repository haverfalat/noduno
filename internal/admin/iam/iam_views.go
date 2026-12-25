package iam

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

type iamView struct {
	b        *Handler
	perms    []protocol.PermissionDef
	accounts []protocol.IAMAccount
	groups   []protocol.AccountGroup
	roles    []protocol.Role
	policies []protocol.Policy

	acctList   *ui.RecordList
	acctStatus *widget.Label
	grpList    *ui.RecordList
	roleList   *ui.RecordList
	polList    *ui.RecordList

	simUserSel *widget.Select
	simPermSel *widget.Select
}

func formatIAMScope(st, sid string) string {
	switch st {
	case "device_group":
		return "Device Group: " + sid
	case "device":
		return "Device #" + sid
	default:
		return "Global (All Devices)"
	}
}

func (v *iamView) makeScopePicker() (*widget.Select, *widget.Select, func() (string, string)) {
	stSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
	tgSel := widget.NewSelect([]string{"(All / Global)"}, nil)
	tgIDs := map[string]string{"(All / Global)": ""}
	stSel.OnChanged = func(st string) {
		switch st {
		case "device_group":
			var opts []string
			tgIDs = map[string]string{}
			for _, dg := range v.b.Data().Groups {
				opts = append(opts, dg.Name)
				tgIDs[dg.Name] = dg.Name
			}
			if len(opts) == 0 {
				opts = []string{"(No device groups)"}
			}
			tgSel.Options = opts
			tgSel.SetSelected(opts[0])
			tgSel.Enable()
		case "device":
			var opts []string
			tgIDs = map[string]string{}
			for _, dev := range v.b.Data().Devices {
				lbl := fmt.Sprintf("%s (#%d)", dev.Host, dev.ID)
				opts = append(opts, lbl)
				tgIDs[lbl] = strconv.FormatInt(dev.ID, 10)
			}
			if len(opts) == 0 {
				opts = []string{"(No devices)"}
			}
			tgSel.Options = opts
			tgSel.SetSelected(opts[0])
			tgSel.Enable()
		default:
			tgIDs = map[string]string{"(All / Global)": ""}
			tgSel.Options = []string{"(All / Global)"}
			tgSel.SetSelected("(All / Global)")
			tgSel.Disable()
		}
	}
	stSel.SetSelected("global")
	tgSel.SetSelected("(All / Global)")
	tgSel.Disable()
	return stSel, tgSel, func() (string, string) {
		return stSel.Selected, tgIDs[tgSel.Selected]
	}
}

func (v *iamView) reloadAll() {
	v.b.Request("GET", "/iam/permissions", nil, &v.perms, func() {
		ids := make([]string, len(v.perms))
		for i, p := range v.perms {
			ids[i] = p.ID
		}
		v.simPermSel.Options = ids
		if v.simPermSel.Selected == "" && len(ids) > 0 {
			v.simPermSel.SetSelected(ids[0])
		}
	})
	v.b.Request("GET", "/iam/accounts", nil, &v.accounts, func() {
		var rows []ui.Record
		var names []string
		for _, a := range v.accounts {
			acct := a
			names = append(names, acct.Username)
			stCell := ui.Value(acct.Status)
			if acct.Status == "active" {
				stCell.Importance = widget.SuccessImportance
			} else {
				stCell.Importance = widget.DangerImportance
			}
			kind := "Member"
			if acct.Admin {
				kind = "Administrator"
			}
			var rNames []string
			for _, r := range acct.Roles {
				rNames = append(rNames, r.RoleName)
			}
			rows = append(rows, ui.Record{
				Key: acct.Username,
				Cells: []ui.Cell{
					ui.Value(acct.Username),
					ui.Value(acct.DisplayName),
					stCell,
					ui.Value(kind),
					ui.Value(strings.Join(acct.Groups, ", ")),
					ui.Value(strings.Join(rNames, ", ")),
					ui.Value(strconv.Itoa(acct.Sessions)),
					ui.Value(acct.LastLogin),
				},
				Activate: func() { v.openAccountEditor(acct) },
			})
		}
		v.acctList.Set(rows)
		v.simUserSel.Options = names
		if v.simUserSel.Selected == "" && len(names) > 0 {
			v.simUserSel.SetSelected(names[0])
		}
		v.acctStatus.SetText(fmt.Sprintf("%d account(s)", len(v.accounts)))
	})
	v.b.Request("GET", "/iam/groups", nil, &v.groups, func() {
		var rows []ui.Record
		for _, g := range v.groups {
			grp := g
			var rNames []string
			for _, r := range grp.Roles {
				rNames = append(rNames, r.RoleName)
			}
			rows = append(rows, ui.Record{
				Key: fmt.Sprint(grp.ID),
				Cells: []ui.Cell{
					ui.Value(grp.Name),
					ui.Value(grp.ParentName),
					ui.Value(fmt.Sprintf("%d (%s)", len(grp.Members), strings.Join(grp.Members, ", "))),
					ui.Value(strings.Join(rNames, ", ")),
					ui.Value(grp.Owner),
					ui.Value(grp.Description),
				},
				Activate: func() { v.openGroupEditor(&grp) },
			})
		}
		v.grpList.Set(rows)
	})
	v.b.Request("GET", "/iam/roles", nil, &v.roles, func() {
		var rows []ui.Record
		for _, r := range v.roles {
			rl := r
			kind := "Custom"
			if rl.System {
				kind = "System"
			}
			rows = append(rows, ui.Record{
				Key:      fmt.Sprint(rl.ID),
				Cells:    []ui.Cell{ui.Value(rl.Name), ui.Value(kind), ui.Value(fmt.Sprintf("%d perms", len(rl.Permissions))), ui.Value(rl.Description)},
				Activate: func() { v.openRoleEditor(&rl) },
			})
		}
		v.roleList.Set(rows)
	})
	v.b.Request("GET", "/iam/policies", nil, &v.policies, func() {
		var rows []ui.Record
		for _, p := range v.policies {
			pol := p
			eff := ui.Cell{Text: strings.ToUpper(pol.Effect), Importance: widget.SuccessImportance}
			if pol.Effect == "deny" {
				eff.Importance = widget.DangerImportance
			}
			cond := strings.TrimSpace(pol.Conditions.DeviceGroup + " " + pol.Conditions.TimeWindow)
			en := "Yes"
			if !pol.Enabled {
				en = "No"
			}
			rows = append(rows, ui.Record{
				Key: fmt.Sprint(pol.ID),
				Cells: []ui.Cell{
					ui.Value(pol.Name),
					eff,
					ui.Value(pol.ScopeType + ":" + pol.ScopeID),
					ui.Value(cond),
					ui.Value(fmt.Sprintf("%d binding(s)", len(pol.Subjects))),
					ui.Value(en),
				},
				Activate: func() { v.openPolicyEditor(&pol) },
			})
		}
		v.polList.Set(rows)
	})
}

func (v *iamView) runBulkAcct(action string) {
	sel := v.acctList.Selection.Selected(v.acctList.SourceKeys())
	if len(sel) == 0 {
		dialog.ShowInformation("Select accounts", "Select one or more accounts first.", v.b.Window)
		return
	}
	dialog.ShowConfirm("Bulk Account Action", fmt.Sprintf("Apply '%s' to %d selected account(s)?", action, len(sel)), func(ok bool) {
		if !ok {
			return
		}
		var outcomes []protocol.BulkAccountOutcome
		v.b.Request("POST", "/iam/accounts/bulk", protocol.BulkAccountRequest{Usernames: sel, Action: action}, &outcomes, func() {
			okCnt := 0
			for _, o := range outcomes {
				if o.OK {
					okCnt++
				}
			}
			v.acctStatus.SetText(fmt.Sprintf("Bulk %s: %d/%d succeeded", action, okCnt, len(outcomes)))
			v.reloadAll()
		})
	}, v.b.Window)
}

func (b *Handler) iamPage() fyne.CanvasObject {
	v := &iamView{
		b:          b,
		acctList:   ui.NewRecordList([]string{"Username", "Display Name", "Status", "Type", "Groups", "Roles", "Sessions", "Last Login"}, "No accounts found"),
		acctStatus: widget.NewLabel("Ready"),
		grpList:    ui.NewRecordList([]string{"Group", "Parent", "Members", "Roles", "Owner", "Description"}, "No account groups created"),
		roleList:   ui.NewRecordList([]string{"Role", "Type", "Permissions", "Description"}, "No roles found"),
		polList:    ui.NewRecordList([]string{"Policy", "Effect", "Scope", "Conditions", "Subjects", "Enabled"}, "No policies configured"),
		simUserSel: widget.NewSelect(nil, nil),
		simPermSel: widget.NewSelect(nil, nil),
	}

	acctSearch := ui.NewSearch("Filter accounts", func(q string) { v.acctList.Filter(q) })
	grpSearch := ui.NewSearch("Filter account groups", func(q string) { v.grpList.Filter(q) })
	roleSearch := ui.NewSearch("Filter roles", func(q string) { v.roleList.Filter(q) })
	polSearch := ui.NewSearch("Filter policies", func(q string) { v.polList.Filter(q) })

	acctBar := container.NewVBox(acctSearch, container.NewHScroll(container.NewHBox(
		ui.Primary("New account", theme.ContentAddIcon(), b.CreateUser),
		widget.NewButton("Enable", func() { v.runBulkAcct("enable") }),
		widget.NewButton("Disable", func() { v.runBulkAcct("disable") }),
		widget.NewButton("Suspend", func() { v.runBulkAcct("suspend") }),
		widget.NewButton("Revoke Sessions", func() { v.runBulkAcct("revoke_sessions") }),
		widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), v.reloadAll),
	)))

	grpBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		ui.Primary("New group", theme.ContentAddIcon(), func() { v.openGroupEditor(nil) }),
		widget.NewButton("Add member", func() {
			sel := v.grpList.Selection.Selected(v.grpList.SourceKeys())
			if len(sel) != 1 {
				return
			}
			userE := widget.NewEntry()
			dialog.ShowForm("Add Member to Group", "Add", "Cancel", []*widget.FormItem{widget.NewFormItem("Username", userE)}, func(ok bool) {
				if ok && strings.TrimSpace(userE.Text) != "" {
					b.Request("POST", "/iam/groups/"+sel[0]+"/members", map[string]string{"Username": strings.TrimSpace(userE.Text)}, nil, v.reloadAll)
				}
			}, b.Window)
		}),
		widget.NewButton("Assign role", func() {
			sel := v.grpList.Selection.Selected(v.grpList.SourceKeys())
			if len(sel) != 1 || len(v.roles) == 0 {
				return
			}
			var names []string
			idMap := map[string]int64{}
			for _, r := range v.roles {
				names = append(names, r.Name)
				idMap[r.Name] = r.ID
			}
			rSel := widget.NewSelect(names, nil)
			rSel.SetSelected(names[0])
			dialog.ShowForm("Assign Role to Group", "Assign", "Cancel", []*widget.FormItem{widget.NewFormItem("Role", rSel)}, func(ok bool) {
				if ok {
					b.Request("POST", "/iam/groups/"+sel[0]+"/roles", protocol.RoleAssignment{RoleID: idMap[rSel.Selected], ScopeType: "global"}, nil, v.reloadAll)
				}
			}, b.Window)
		}),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			if sel := v.grpList.Selection.Selected(v.grpList.SourceKeys()); len(sel) == 1 {
				b.Request("DELETE", "/iam/groups/"+sel[0], nil, nil, v.reloadAll)
			}
		}),
	), grpSearch)

	roleBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		ui.Primary("New role", theme.ContentAddIcon(), func() { v.openRoleEditor(nil) }),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			if sel := v.roleList.Selection.Selected(v.roleList.SourceKeys()); len(sel) == 1 {
				b.Request("DELETE", "/iam/roles/"+sel[0], nil, nil, v.reloadAll)
			}
		}),
	), roleSearch)

	polBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		ui.Primary("New policy", theme.ContentAddIcon(), func() { v.openPolicyEditor(nil) }),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			if sel := v.polList.Selection.Selected(v.polList.SourceKeys()); len(sel) == 1 {
				b.Request("DELETE", "/iam/policies/"+sel[0], nil, nil, v.reloadAll)
			}
		}),
	), polSearch)

	tabs := container.NewAppTabs(
		container.NewTabItem("Accounts", container.NewPadded(container.NewBorder(acctBar, v.acctStatus, nil, nil, v.acctList.Container))),
		container.NewTabItem("Account Groups", container.NewPadded(container.NewBorder(grpBar, nil, nil, nil, v.grpList.Container))),
		container.NewTabItem("Roles", container.NewPadded(container.NewBorder(roleBar, nil, nil, nil, v.roleList.Container))),
		container.NewTabItem("Policies", container.NewPadded(container.NewBorder(polBar, nil, nil, nil, v.polList.Container))),
		container.NewTabItem("Simulator", container.NewPadded(v.simulatorTab())),
	)
	b.SetRefreshIAM(v.reloadAll)
	v.reloadAll()
	return tabs
}
