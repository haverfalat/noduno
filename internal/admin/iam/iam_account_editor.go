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

func (v *iamView) openAccountEditor(a protocol.IAMAccount) {
	b := v.b
	effTab, loadEff := v.accountEffectiveTab(a)
	accessStatus := widget.NewLabel("")
	accessStatus.Wrapping = fyne.TextWrapWord
	devGroupBox := container.NewVBox()
	grantRoleFor := func(grpName string) string {
		for _, g := range b.Data().Grants {
			if g.Username == a.Username && g.Group == grpName {
				return g.Role
			}
		}
		return "none"
	}
	if len(b.Data().Groups) == 0 {
		devGroupBox.Add(widget.NewLabel("No device groups created yet. Create one in the Groups tab first."))
	} else {
		for _, dg := range b.Data().Groups {
			grpName := dg.Name
			sel := widget.NewSelect([]string{"none (No Access)", "viewer (Read-Only)", "operator (Full Control)"}, nil)
			switch grantRoleFor(grpName) {
			case "viewer":
				sel.SetSelected("viewer (Read-Only)")
			case "operator":
				sel.SetSelected("operator (Full Control)")
			default:
				sel.SetSelected("none (No Access)")
			}
			sel.OnChanged = func(val string) {
				roleVal := "none"
				if strings.HasPrefix(val, "viewer") {
					roleVal = "viewer"
				} else if strings.HasPrefix(val, "operator") {
					roleVal = "operator"
				}
				accessStatus.SetText("Saving " + val + " for " + grpName + "...")
				b.Request("POST", "/access", protocol.Grant{Username: a.Username, Group: grpName, Role: roleVal}, nil, func() {
					accessStatus.SetText("Saved: " + grpName + " -> " + val)
					b.Refresh()
					loadEff()
				})
			}
			devGroupBox.Add(container.NewBorder(nil, nil, widget.NewLabelWithStyle(grpName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), sel))
		}
	}

	roleByName := map[string]protocol.Role{}
	roleNames := make([]string, 0, len(v.roles))
	for _, r := range v.roles {
		roleNames = append(roleNames, r.Name)
		roleByName[r.Name] = r
	}

	assignedBox := container.NewVBox()
	roleStatus := widget.NewLabel("")
	roleStatus.Wrapping = fyne.TextWrapWord
	var renderAssigned func()
	renderAssigned = func() {
		assignedBox.Objects = nil
		if len(a.Roles) == 0 {
			assignedBox.Add(widget.NewLabel("No IAM roles assigned directly to this account."))
		} else {
			for _, ra := range a.Roles {
				assignment := ra
				desc := ""
				if rDef, ok := roleByName[assignment.RoleName]; ok && rDef.Description != "" {
					desc = " - " + rDef.Description
				}
				lbl := widget.NewLabel(fmt.Sprintf("%s  [%s]%s", assignment.RoleName, formatIAMScope(assignment.ScopeType, assignment.ScopeID), desc))
				lbl.Wrapping = fyne.TextWrapWord
				remBtn := widget.NewButtonWithIcon("Remove", theme.DeleteIcon(), func() {
					roleStatus.SetText("Removing role " + assignment.RoleName + "...")
					b.Request("DELETE", "/iam/accounts/"+a.Username+"/roles", assignment, nil, func() {
						roleStatus.SetText("Removed role " + assignment.RoleName)
						var kept []protocol.RoleAssignment
						for _, existing := range a.Roles {
							if existing.RoleID != assignment.RoleID || existing.ScopeType != assignment.ScopeType || existing.ScopeID != assignment.ScopeID {
								kept = append(kept, existing)
							}
						}
						a.Roles = kept
						renderAssigned()
						loadEff()
						v.reloadAll()
					})
				})
				remBtn.Importance = widget.DangerImportance
				assignedBox.Add(container.NewBorder(nil, nil, nil, remBtn, lbl))
			}
		}
		assignedBox.Refresh()
	}
	renderAssigned()

	roleSel := widget.NewSelect(roleNames, nil)
	rolePreviewDesc := widget.NewLabel("")
	rolePreviewDesc.Wrapping = fyne.TextWrapWord
	rolePreviewPerms := widget.NewLabel("")
	rolePreviewPerms.Wrapping = fyne.TextWrapWord
	updateRolePreview := func(name string) {
		rDef, ok := roleByName[name]
		if !ok {
			rolePreviewDesc.SetText("")
			rolePreviewPerms.SetText("")
			return
		}
		kind := "Custom Role"
		if rDef.System {
			kind = "Built-in System Role"
		}
		rolePreviewDesc.SetText(fmt.Sprintf("%s: %s", kind, rDef.Description))
		if len(rDef.Permissions) == 0 {
			rolePreviewPerms.SetText("Grants: (no permissions)")
		} else if len(rDef.Permissions) > 10 {
			rolePreviewPerms.SetText(fmt.Sprintf("Grants %d permissions: %s, ...", len(rDef.Permissions), strings.Join(rDef.Permissions[:10], ", ")))
		} else {
			rolePreviewPerms.SetText(fmt.Sprintf("Grants %d permissions: %s", len(rDef.Permissions), strings.Join(rDef.Permissions, ", ")))
		}
	}
	roleSel.OnChanged = updateRolePreview
	if len(roleNames) > 0 {
		roleSel.SetSelected(roleNames[0])
		updateRolePreview(roleNames[0])
	}

	roleScopeTypeSel, roleScopeTargetSel, getRoleScope := v.makeScopePicker()
	assignRoleBtn := ui.Primary("Assign Role", theme.ContentAddIcon(), func() {
		rDef, ok := roleByName[roleSel.Selected]
		if !ok || rDef.ID == 0 {
			return
		}
		st, sid := getRoleScope()
		ra := protocol.RoleAssignment{RoleID: rDef.ID, RoleName: rDef.Name, ScopeType: st, ScopeID: sid}
		roleStatus.SetText("Assigning " + rDef.Name + "...")
		b.Request("POST", "/iam/accounts/"+a.Username+"/roles", ra, nil, func() {
			roleStatus.SetText("Assigned " + rDef.Name + " (" + formatIAMScope(st, sid) + ")")
			exists := false
			for _, existing := range a.Roles {
				if existing.RoleID == ra.RoleID && existing.ScopeType == ra.ScopeType && existing.ScopeID == ra.ScopeID {
					exists = true
					break
				}
			}
			if !exists {
				a.Roles = append(a.Roles, ra)
			}
			renderAssigned()
			loadEff()
			v.reloadAll()
		})
	})

	permByID := map[string]protocol.PermissionDef{}
	permIDs := make([]string, len(v.perms))
	for i, p := range v.perms {
		permIDs[i] = p.ID
		permByID[p.ID] = p
	}
	permSel := widget.NewSelect(permIDs, nil)
	permDescLbl := widget.NewLabel("")
	permDescLbl.Wrapping = fyne.TextWrapWord
	permSel.OnChanged = func(id string) {
		if pDef, ok := permByID[id]; ok {
			permDescLbl.SetText(fmt.Sprintf("[%s] %s - %s", pDef.Category, pDef.Name, pDef.Description))
		} else {
			permDescLbl.SetText("")
		}
	}
	if len(permIDs) > 0 {
		permSel.SetSelected(permIDs[0])
		permSel.OnChanged(permIDs[0])
	}
	ovScopeTypeSel, ovScopeTargetSel, getOvScope := v.makeScopePicker()
	effSel := widget.NewSelect([]string{"allow", "deny"}, nil)
	effSel.SetSelected("allow")
	ovStatus := widget.NewLabel("")
	ovStatus.Wrapping = fyne.TextWrapWord

	directBox := container.NewVBox()
	var renderDirect func()
	renderDirect = func() {
		directBox.Objects = nil
		if len(a.DirectPermissions) == 0 {
			directBox.Add(widget.NewLabel("No direct permission overrides set on this account."))
		} else {
			for _, dp := range a.DirectPermissions {
				item := dp
				lbl := widget.NewLabel(fmt.Sprintf("[%s] %s  (%s)", strings.ToUpper(item.Effect), item.Permission, formatIAMScope(item.ScopeType, item.ScopeID)))
				lbl.Wrapping = fyne.TextWrapWord
				remBtn := widget.NewButtonWithIcon("Remove", theme.DeleteIcon(), func() {
					ovStatus.SetText("Removing override for " + item.Permission + "...")
					b.Request("DELETE", "/iam/accounts/"+a.Username+"/permissions", item, nil, func() {
						ovStatus.SetText("Removed override for " + item.Permission)
						var kept []protocol.DirectPermission
						for _, existing := range a.DirectPermissions {
							if existing.Permission != item.Permission || existing.ScopeType != item.ScopeType || existing.ScopeID != item.ScopeID {
								kept = append(kept, existing)
							}
						}
						a.DirectPermissions = kept
						renderDirect()
						loadEff()
						v.reloadAll()
					})
				})
				remBtn.Importance = widget.DangerImportance
				directBox.Add(container.NewBorder(nil, nil, nil, remBtn, lbl))
			}
		}
		directBox.Refresh()
	}
	renderDirect()

	grantPermBtn := ui.Primary("Apply Override", theme.ConfirmIcon(), func() {
		if permSel.Selected == "" {
			return
		}
		st, sid := getOvScope()
		dp := protocol.DirectPermission{Permission: permSel.Selected, Effect: effSel.Selected, ScopeType: st, ScopeID: sid}
		ovStatus.SetText("Saving override...")
		b.Request("POST", "/iam/accounts/"+a.Username+"/permissions", dp, nil, func() {
			ovStatus.SetText(fmt.Sprintf("Saved %s override for %s (%s)", strings.ToUpper(dp.Effect), dp.Permission, formatIAMScope(st, sid)))
			replaced := false
			for i, existing := range a.DirectPermissions {
				if existing.Permission == dp.Permission && existing.ScopeType == dp.ScopeType && existing.ScopeID == dp.ScopeID {
					a.DirectPermissions[i] = dp
					replaced = true
					break
				}
			}
			if !replaced {
				a.DirectPermissions = append(a.DirectPermissions, dp)
			}
			renderDirect()
			loadEff()
			v.reloadAll()
		})
	})

	accessHint := widget.NewLabel("Quickly grant read-only or full operator control over a computer group.")
	accessHint.Wrapping = fyne.TextWrapWord
	accessTab := container.NewVScroll(container.NewVBox(
		ui.Heading("1. Device Group Access (Computers & Control)"), accessHint, devGroupBox, accessStatus,
		widget.NewSeparator(), ui.Heading("2. Assigned IAM Roles"), assignedBox, roleStatus,
		widget.NewSeparator(), ui.Heading("3. Add IAM Role"),
		container.NewGridWithColumns(2, roleSel, roleScopeTypeSel),
		container.NewBorder(nil, nil, nil, assignRoleBtn, roleScopeTargetSel),
		rolePreviewDesc, rolePreviewPerms,
	))

	ovHint := widget.NewLabel("Override a single permission for a specific scope. Explicit Deny always overrides Roles and Group Access.")
	ovHint.Wrapping = fyne.TextWrapWord
	overridesTab := container.NewVScroll(container.NewVBox(
		ui.Heading("Add or Update Direct Override"), ovHint,
		container.NewBorder(nil, nil, widget.NewLabel("Permission:"), nil, permSel), permDescLbl,
		container.NewGridWithColumns(2, ovScopeTypeSel, ovScopeTargetSel),
		container.NewBorder(nil, nil, widget.NewLabel("Effect:"), grantPermBtn, effSel),
		ovStatus, widget.NewSeparator(), ui.Heading("Active Direct Overrides"), directBox,
	))

	profileTab := v.accountProfileTab(a, loadEff)

	tabs := container.NewAppTabs(
		container.NewTabItem("Access & Roles", accessTab),
		container.NewTabItem("Direct Overrides", overridesTab),
		container.NewTabItem("Effective Permissions", effTab),
		container.NewTabItem("Profile & Password", profileTab),
	)
	loadEff()
	dlg := dialog.NewCustom("Account: "+a.Username, "Close", tabs, b.Window)
	ui.FitDialog(dlg, b.Window, 840, 580)
	dlg.Show()
}
