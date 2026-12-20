package main

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

func (b *dashboard) iamPage() fyne.CanvasObject {
	var perms []protocol.PermissionDef
	var accounts []protocol.IAMAccount
	var groups []protocol.AccountGroup
	var roles []protocol.Role
	var policies []protocol.Policy

	// 1. Accounts sub-tab
	acctList := newRecordList([]string{"Username", "Display Name", "Status", "Type", "Groups", "Roles", "Sessions", "Last Login"}, "No accounts found")
	acctSearch := newSearch("Filter accounts", func(q string) { acctList.filter(q) })
	acctStatus := widget.NewLabel("Ready")

	// 2. Account Groups sub-tab
	grpList := newRecordList([]string{"Group", "Parent", "Members", "Roles", "Owner", "Description"}, "No account groups created")
	grpSearch := newSearch("Filter account groups", func(q string) { grpList.filter(q) })

	// 3. Roles sub-tab
	roleList := newRecordList([]string{"Role", "Type", "Permissions", "Description"}, "No roles found")
	roleSearch := newSearch("Filter roles", func(q string) { roleList.filter(q) })

	// 4. Policies sub-tab
	polList := newRecordList([]string{"Policy", "Effect", "Scope", "Conditions", "Subjects", "Enabled"}, "No policies configured")
	polSearch := newSearch("Filter policies", func(q string) { polList.filter(q) })

	var reloadAll func()

	openAccountEditor := func(a protocol.IAMAccount) {
		dispE := widget.NewEntry()
		dispE.SetText(a.DisplayName)
		emailE := widget.NewEntry()
		emailE.SetText(a.Email)
		statusSel := widget.NewSelect([]string{"active", "disabled", "suspended", "pending", "expired"}, nil)
		statusSel.SetSelected(a.Status)
		notesE := widget.NewEntry()
		notesE.SetText(a.Notes)
		adminChk := widget.NewCheck("Built-in Administrator", nil)
		adminChk.SetChecked(a.Admin)

		// Effective permissions table
		effList := newRecordList([]string{"Permission", "Result", "Sources / Restrictions"}, "Loading effective permissions…")
		effSearch := newSearch("Filter permissions", func(q string) { effList.filter(q) })
		effScopeSel := widget.NewSelect([]string{"global"}, nil)
		effScopeOpts := []string{"global"}
		for _, dg := range b.data.Groups {
			effScopeOpts = append(effScopeOpts, "device_group:"+dg.Name)
		}
		for _, dev := range b.data.Devices {
			effScopeOpts = append(effScopeOpts, fmt.Sprintf("device:%d (%s)", dev.ID, dev.Host))
		}
		effScopeSel.Options = effScopeOpts
		effScopeSel.SetSelected("global")

		loadEff := func() {
			q := ""
			if effScopeSel.Selected != "global" {
				if grp, ok := strings.CutPrefix(effScopeSel.Selected, "device_group:"); ok {
					q = "?scope_type=device_group&scope_id=" + grp
				} else if rest, ok := strings.CutPrefix(effScopeSel.Selected, "device:"); ok {
					devID := strings.SplitN(rest, " ", 2)[0]
					q = "?scope_type=device&scope_id=" + devID
				}
			}
			var decs []protocol.EffectiveDecision
			b.request("GET", "/iam/accounts/"+a.Username+"/effective"+q, nil, &decs, func() {
				var rows []record
				for _, d := range decs {
					res := cell{text: "DENIED", importance: widget.DangerImportance}
					if d.Allowed {
						res = cell{text: "ALLOWED", importance: widget.SuccessImportance}
					}
					why := d.Reason
					if len(d.Sources) > 0 {
						why = strings.Join(d.Sources, "; ")
					}
					if len(d.Restrictions) > 0 {
						why = "RESTRICTED: " + strings.Join(d.Restrictions, "; ")
					}
					rows = append(rows, record{key: d.Permission, cells: []cell{value(d.Permission), res, value(why)}})
				}
				effList.set(rows)
			})
		}
		effScopeSel.OnChanged = func(string) { loadEff() }

		makeScopePicker := func() (*widget.Select, *widget.Select, func() (string, string)) {
			stSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
			tgSel := widget.NewSelect([]string{"(All / Global)"}, nil)
			tgIDs := map[string]string{"(All / Global)": ""}
			stSel.OnChanged = func(st string) {
				switch st {
				case "device_group":
					var opts []string
					tgIDs = map[string]string{}
					for _, dg := range b.data.Groups {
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
					for _, dev := range b.data.Devices {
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

		formatScope := func(st, sid string) string {
			switch st {
			case "device_group":
				return "Device Group: " + sid
			case "device":
				return "Device #" + sid
			default:
				return "Global (All Devices)"
			}
		}

		// 1. Device Group Access (1-click Viewer / Operator / None per Device Group)
		accessStatus := widget.NewLabel("")
		accessStatus.Wrapping = fyne.TextWrapWord
		devGroupBox := container.NewVBox()
		grantRoleFor := func(grpName string) string {
			for _, g := range b.data.Grants {
				if g.Username == a.Username && g.Group == grpName {
					return g.Role
				}
			}
			return "none"
		}
		if len(b.data.Groups) == 0 {
			devGroupBox.Add(widget.NewLabel("No device groups created yet. Create one in the Groups tab first."))
		} else {
			for _, dg := range b.data.Groups {
				grpName := dg.Name
				curRole := grantRoleFor(grpName)
				sel := widget.NewSelect([]string{"none (No Access)", "viewer (Read-Only)", "operator (Full Control)"}, nil)
				switch curRole {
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
					b.request("POST", "/access", protocol.Grant{Username: a.Username, Group: grpName, Role: roleVal}, nil, func() {
						accessStatus.SetText("Saved: " + grpName + " -> " + val)
						b.refresh()
						loadEff()
					})
				}
				devGroupBox.Add(container.NewBorder(nil, nil, widget.NewLabelWithStyle(grpName, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), sel))
			}
		}

		// 2. Assigned IAM Roles list (with description + Remove button)
		roleByName := map[string]protocol.Role{}
		roleNames := make([]string, 0, len(roles))
		for _, r := range roles {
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
					lbl := widget.NewLabel(fmt.Sprintf("%s  [%s]%s", assignment.RoleName, formatScope(assignment.ScopeType, assignment.ScopeID), desc))
					lbl.Wrapping = fyne.TextWrapWord
					remBtn := widget.NewButtonWithIcon("Remove", theme.DeleteIcon(), func() {
						roleStatus.SetText("Removing role " + assignment.RoleName + "...")
						b.request("DELETE", "/iam/accounts/"+a.Username+"/roles", assignment, nil, func() {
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
							reloadAll()
						})
					})
					remBtn.Importance = widget.DangerImportance
					assignedBox.Add(container.NewBorder(nil, nil, nil, remBtn, lbl))
				}
			}
			assignedBox.Refresh()
		}
		renderAssigned()

		// 3. Role assignment controls with live Role Preview card + independent Scope Picker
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

		roleScopeTypeSel, roleScopeTargetSel, getRoleScope := makeScopePicker()
		assignRoleBtn := primary("Assign Role", theme.ContentAddIcon(), func() {
			rDef, ok := roleByName[roleSel.Selected]
			if !ok || rDef.ID == 0 {
				return
			}
			st, sid := getRoleScope()
			ra := protocol.RoleAssignment{
				RoleID: rDef.ID, RoleName: rDef.Name, ScopeType: st, ScopeID: sid,
			}
			roleStatus.SetText("Assigning " + rDef.Name + "...")
			b.request("POST", "/iam/accounts/"+a.Username+"/roles", ra, nil, func() {
				roleStatus.SetText("Assigned " + rDef.Name + " (" + formatScope(st, sid) + ")")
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
				reloadAll()
			})
		})

		// Direct permission override controls (dedicated tab with independent scope, live description, feedback, and active list)
		permByID := map[string]protocol.PermissionDef{}
		permIDs := make([]string, len(perms))
		for i, p := range perms {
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
		ovScopeTypeSel, ovScopeTargetSel, getOvScope := makeScopePicker()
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
					lbl := widget.NewLabel(fmt.Sprintf("[%s] %s  (%s)", strings.ToUpper(item.Effect), item.Permission, formatScope(item.ScopeType, item.ScopeID)))
					lbl.Wrapping = fyne.TextWrapWord
					remBtn := widget.NewButtonWithIcon("Remove", theme.DeleteIcon(), func() {
						ovStatus.SetText("Removing override for " + item.Permission + "...")
						b.request("DELETE", "/iam/accounts/"+a.Username+"/permissions", item, nil, func() {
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
							reloadAll()
						})
					})
					remBtn.Importance = widget.DangerImportance
					directBox.Add(container.NewBorder(nil, nil, nil, remBtn, lbl))
				}
			}
			directBox.Refresh()
		}
		renderDirect()

		grantPermBtn := primary("Apply Override", theme.ConfirmIcon(), func() {
			if permSel.Selected == "" {
				return
			}
			st, sid := getOvScope()
			dp := protocol.DirectPermission{
				Permission: permSel.Selected, Effect: effSel.Selected, ScopeType: st, ScopeID: sid,
			}
			ovStatus.SetText("Saving override...")
			b.request("POST", "/iam/accounts/"+a.Username+"/permissions", dp, nil, func() {
				ovStatus.SetText(fmt.Sprintf("Saved %s override for %s (%s)", strings.ToUpper(dp.Effect), dp.Permission, formatScope(st, sid)))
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
				reloadAll()
			})
		})

		profileStatus := widget.NewLabel("")
		profileStatus.Wrapping = fyne.TextWrapWord
		saveBtn := primary("Save Account", theme.ConfirmIcon(), func() {
			adm := adminChk.Checked
			profileStatus.SetText("Saving account...")
			b.request("PUT", "/iam/accounts/"+a.Username, protocol.IAMAccountUpdate{
				DisplayName: dispE.Text, Email: emailE.Text, Status: statusSel.Selected, Notes: notesE.Text, Admin: &adm,
			}, nil, func() {
				profileStatus.SetText("Account saved.")
				reloadAll()
				loadEff()
			})
		})
		revokeBtn := widget.NewButton("Revoke Sessions", func() {
			b.request("POST", "/iam/accounts/"+a.Username+"/revoke-sessions", nil, nil, func() {
				profileStatus.SetText("All active sessions revoked.")
				reloadAll()
			})
		})
		resetPWBtn := widget.NewButton("Reset Password", func() {
			newPW, confPW := widget.NewPasswordEntry(), widget.NewPasswordEntry()
			newPW.SetPlaceHolder("12 to 72 bytes")
			dialog.ShowForm("Reset Password for "+a.Username, "Update", "Cancel", []*widget.FormItem{
				widget.NewFormItem("New password", newPW),
				widget.NewFormItem("Confirm password", confPW),
			}, func(ok bool) {
				if !ok {
					return
				}
				if newPW.Text != confPW.Text {
					dialog.ShowInformation("Reset Password", "Passwords do not match.", b.Window)
					return
				}
				if len(newPW.Text) < 12 || len(newPW.Text) > 72 {
					dialog.ShowInformation("Reset Password", "Password must be 12 to 72 bytes.", b.Window)
					return
				}
				b.request("POST", "/users/"+a.Username+"/password", map[string]string{"new_password": newPW.Text}, nil, func() {
					dialog.ShowInformation("Password Reset", "Updated password for "+a.Username, b.Window)
				})
			}, b.Window)
		})

		profileForm := widget.NewForm(
			widget.NewFormItem("Display Name", dispE),
			widget.NewFormItem("Email", emailE),
			widget.NewFormItem("Status", statusSel),
			widget.NewFormItem("Notes", notesE),
			widget.NewFormItem("Privilege", adminChk),
		)

		accessHint := widget.NewLabel("Quickly grant read-only or full operator control over a computer group.")
		accessHint.Wrapping = fyne.TextWrapWord
		accessTab := container.NewVScroll(container.NewVBox(
			heading("1. Device Group Access (Computers & Control)"),
			accessHint,
			devGroupBox,
			accessStatus,
			widget.NewSeparator(),
			heading("2. Assigned IAM Roles"),
			assignedBox,
			roleStatus,
			widget.NewSeparator(),
			heading("3. Add IAM Role"),
			container.NewGridWithColumns(2, roleSel, roleScopeTypeSel),
			container.NewBorder(nil, nil, nil, assignRoleBtn, roleScopeTargetSel),
			rolePreviewDesc,
			rolePreviewPerms,
		))

		ovHint := widget.NewLabel("Override a single permission for a specific scope. Explicit Deny always overrides Roles and Group Access.")
		ovHint.Wrapping = fyne.TextWrapWord
		overridesTab := container.NewVScroll(container.NewVBox(
			heading("Add or Update Direct Override"),
			ovHint,
			container.NewBorder(nil, nil, widget.NewLabel("Permission:"), nil, permSel),
			permDescLbl,
			container.NewGridWithColumns(2, ovScopeTypeSel, ovScopeTargetSel),
			container.NewBorder(nil, nil, widget.NewLabel("Effect:"), grantPermBtn, effSel),
			ovStatus,
			widget.NewSeparator(),
			heading("Active Direct Overrides"),
			directBox,
		))

		profileTab := container.NewVScroll(container.NewVBox(
			profileForm,
			container.NewHScroll(container.NewHBox(saveBtn, resetPWBtn, revokeBtn)),
			profileStatus,
		))

		effHint := widget.NewLabel("Select 'global' or a specific 'device_group:...' / 'device:...' scope to inspect effective permissions.")
		effHint.Wrapping = fyne.TextWrapWord
		effTab := container.NewBorder(
			container.NewVBox(
				container.NewBorder(nil, nil, nil, container.NewHBox(effScopeSel, widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), loadEff)), effSearch),
				effHint,
			),
			nil, nil, nil, effList.Container,
		)

		tabs := container.NewAppTabs(
			container.NewTabItem("Access & Roles", accessTab),
			container.NewTabItem("Direct Overrides", overridesTab),
			container.NewTabItem("Effective Permissions", effTab),
			container.NewTabItem("Profile & Password", profileTab),
		)
		loadEff()
		dlg := dialog.NewCustom("Account: "+a.Username, "Close", tabs, b.Window)
		fitDialog(dlg, b.Window, 840, 580)
		dlg.Show()
	}

	openGroupEditor := func(g *protocol.AccountGroup) {
		nameE, descE := widget.NewEntry(), widget.NewEntry()
		parentOpts := []string{"None (top level)"}
		parentMap := map[string]int64{}
		for _, og := range groups {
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
				b.request("POST", "/iam/groups", payload, &saved, reloadAll)
			}, b.Window)
			return
		}

		// Existing Account Group: allow editing details, toggling Members, and assigning Group Roles.
		memberSet := map[string]bool{}
		for _, m := range g.Members {
			memberSet[m] = true
		}
		memberChecks := container.NewVBox()
		for _, acct := range accounts {
			u := acct.Username
			chk := widget.NewCheck(u, func(on bool) {
				if on {
					b.request("POST", fmt.Sprintf("/iam/groups/%d/members", g.ID), map[string]string{"Username": u}, nil, reloadAll)
				} else {
					b.request("DELETE", fmt.Sprintf("/iam/groups/%d/members/%s", g.ID, u), nil, nil, reloadAll)
				}
			})
			chk.SetChecked(memberSet[u])
			memberChecks.Add(chk)
		}

		roleNames := []string{}
		roleIDByName := map[string]int64{}
		for _, r := range roles {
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
				for _, dg := range b.data.Groups {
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
		curRolesLbl := widget.NewLabel("Assigned roles: " + func() string {
			if len(curRoleLabels) == 0 {
				return "none"
			}
			return strings.Join(curRoleLabels, ", ")
		}())
		curRolesLbl.Wrapping = fyne.TextWrapWord

		assignGrpRoleBtn := primary("Assign Role to Group", theme.ContentAddIcon(), func() {
			rid := roleIDByName[gRoleSel.Selected]
			if rid == 0 {
				return
			}
			sid := ""
			if gScopeSel.Selected == "device_group" && gTargetSel.Selected != "(No device groups)" {
				sid = gTargetSel.Selected
			}
			b.request("POST", fmt.Sprintf("/iam/groups/%d/roles", g.ID), protocol.RoleAssignment{
				RoleID: rid, ScopeType: gScopeSel.Selected, ScopeID: sid,
			}, nil, func() {
				reloadAll()
				curRoleLabels = append(curRoleLabels, gRoleSel.Selected+" ("+gScopeSel.Selected+":"+sid+")")
				curRolesLbl.SetText("Assigned roles: " + strings.Join(curRoleLabels, ", "))
			})
		})

		saveGrpBtn := primary("Save Details", theme.ConfirmIcon(), func() {
			if strings.TrimSpace(nameE.Text) == "" {
				return
			}
			payload := protocol.AccountGroup{ID: g.ID, Name: strings.TrimSpace(nameE.Text), Description: descE.Text}
			if pid, exists := parentMap[parentSel.Selected]; exists {
				payload.ParentID = &pid
			}
			var saved protocol.AccountGroup
			b.request("POST", "/iam/groups", payload, &saved, reloadAll)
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
		fitDialog(dlg, b.Window, 640, 480)
		dlg.Show()
	}

	openRoleEditor := func(r *protocol.Role) {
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
		for _, p := range perms {
			byCat[p.Category] = append(byCat[p.Category], p)
		}
		permBox := container.NewVBox()
		for _, cat := range catOrder {
			list := byCat[cat]
			if len(list) == 0 {
				continue
			}
			checks := []*widget.Check{}
			catGrid := container.NewGridWithColumns(2)
			for _, pd := range list {
				p := pd
				chk := widget.NewCheck(p.Name+" ("+p.ID+")", func(v bool) { selected[p.ID] = v })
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
			permBox.Add(container.NewHBox(heading(cat), layout.NewSpacer(), allBtn, noneBtn))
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
			for k, v := range selected {
				if v {
					ps = append(ps, k)
				}
			}
			payload := protocol.Role{Name: strings.TrimSpace(nameE.Text), Description: descE.Text, Permissions: ps}
			if r != nil {
				payload.ID = r.ID
			}
			var saved protocol.Role
			b.request("POST", "/iam/roles", payload, &saved, reloadAll)
		}, b.Window)
		fitDialog(dlg, b.Window, 760, 560)
		dlg.Show()
	}

	openPolicyEditor := func(p *protocol.Policy) {
		nameE, descE, scopeIDE, timeWinE, devGrpE := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
		effSel := widget.NewSelect([]string{"allow", "deny"}, nil)
		effSel.SetSelected("deny")
		scopeSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
		scopeSel.SetSelected("global")
		permIDs := []string{"*"}
		for _, pd := range perms {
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
			b.request("POST", "/iam/policies", pol, &saved, reloadAll)
		}, b.Window)
		fitDialog(dlg, b.Window, 640, 540)
		dlg.Show()
	}

	// 5. Permission Simulator sub-tab
	simUserSel := widget.NewSelect(nil, nil)
	simPermSel := widget.NewSelect(nil, nil)
	simScopeSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
	simScopeSel.SetSelected("global")
	simScopeIDE := widget.NewEntry()
	simScopeIDE.SetPlaceHolder("Optional Scope ID (e.g. group name or device ID)")
	simOut := widget.NewMultiLineEntry()
	simOut.SetMinRowsVisible(8)
	simOut.SetPlaceHolder("Run a simulation to inspect how roles, nested groups, and policies evaluate…")
	runSimBtn := primary("Simulate Decision", theme.MediaPlayIcon(), func() {
		if simUserSel.Selected == "" || simPermSel.Selected == "" {
			return
		}
		var dec protocol.EffectiveDecision
		b.request("POST", "/iam/simulate", protocol.SimulateRequest{
			Username: simUserSel.Selected, Permission: simPermSel.Selected,
			ScopeType: simScopeSel.Selected, ScopeID: strings.TrimSpace(simScopeIDE.Text),
		}, &dec, func() {
			verdict := "DENIED"
			if dec.Allowed {
				verdict = "ALLOWED"
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "Verdict: %s\n", verdict)
			fmt.Fprintf(&sb, "Account: %s\nPermission: %s\nScope: %s (%s)\n", simUserSel.Selected, dec.Permission, dec.ScopeType, dec.ScopeID)
			fmt.Fprintf(&sb, "Reason: %s\n", dec.Reason)
			if len(dec.Sources) > 0 {
				sb.WriteString("\nGranted / Contributing Sources:\n")
				for _, s := range dec.Sources {
					sb.WriteString("  + " + s + "\n")
				}
			}
			if len(dec.Restrictions) > 0 {
				sb.WriteString("\nExplicit Restrictions / Denies:\n")
				for _, r := range dec.Restrictions {
					sb.WriteString("    " + r + "\n")
				}
			}
			simOut.SetText(sb.String())
		})
	})

	reloadAll = func() {
		b.request("GET", "/iam/permissions", nil, &perms, func() {
			ids := make([]string, len(perms))
			for i, p := range perms {
				ids[i] = p.ID
			}
			simPermSel.Options = ids
			if simPermSel.Selected == "" && len(ids) > 0 {
				simPermSel.SetSelected(ids[0])
			}
		})
		b.request("GET", "/iam/accounts", nil, &accounts, func() {
			var rows []record
			var names []string
			for _, a := range accounts {
				acct := a
				names = append(names, acct.Username)
				stCell := value(acct.Status)
				if acct.Status == "active" {
					stCell.importance = widget.SuccessImportance
				} else {
					stCell.importance = widget.DangerImportance
				}
				kind := "Member"
				if acct.Admin {
					kind = "Administrator"
				}
				var rNames []string
				for _, r := range acct.Roles {
					rNames = append(rNames, r.RoleName)
				}
				rows = append(rows, record{
					key: acct.Username,
					cells: []cell{
						value(acct.Username),
						value(acct.DisplayName),
						stCell,
						value(kind),
						value(strings.Join(acct.Groups, ", ")),
						value(strings.Join(rNames, ", ")),
						value(strconv.Itoa(acct.Sessions)),
						value(acct.LastLogin),
					},
					activate: func() { openAccountEditor(acct) },
				})
			}
			acctList.set(rows)
			simUserSel.Options = names
			if simUserSel.Selected == "" && len(names) > 0 {
				simUserSel.SetSelected(names[0])
			}
			acctStatus.SetText(fmt.Sprintf("%d account(s)", len(accounts)))
		})
		b.request("GET", "/iam/groups", nil, &groups, func() {
			var rows []record
			for _, g := range groups {
				grp := g
				var rNames []string
				for _, r := range grp.Roles {
					rNames = append(rNames, r.RoleName)
				}
				rows = append(rows, record{
					key: fmt.Sprint(grp.ID),
					cells: []cell{
						value(grp.Name),
						value(grp.ParentName),
						value(fmt.Sprintf("%d (%s)", len(grp.Members), strings.Join(grp.Members, ", "))),
						value(strings.Join(rNames, ", ")),
						value(grp.Owner),
						value(grp.Description),
					},
					activate: func() { openGroupEditor(&grp) },
				})
			}
			grpList.set(rows)
		})
		b.request("GET", "/iam/roles", nil, &roles, func() {
			var rows []record
			for _, r := range roles {
				rl := r
				kind := "Custom"
				if rl.System {
					kind = "System"
				}
				rows = append(rows, record{
					key:      fmt.Sprint(rl.ID),
					cells:    []cell{value(rl.Name), value(kind), value(fmt.Sprintf("%d perms", len(rl.Permissions))), value(rl.Description)},
					activate: func() { openRoleEditor(&rl) },
				})
			}
			roleList.set(rows)
		})
		b.request("GET", "/iam/policies", nil, &policies, func() {
			var rows []record
			for _, p := range policies {
				pol := p
				eff := cell{text: strings.ToUpper(pol.Effect), importance: widget.SuccessImportance}
				if pol.Effect == "deny" {
					eff.importance = widget.DangerImportance
				}
				cond := strings.TrimSpace(pol.Conditions.DeviceGroup + " " + pol.Conditions.TimeWindow)
				en := "Yes"
				if !pol.Enabled {
					en = "No"
				}
				rows = append(rows, record{
					key: fmt.Sprint(pol.ID),
					cells: []cell{
						value(pol.Name),
						eff,
						value(pol.ScopeType + ":" + pol.ScopeID),
						value(cond),
						value(fmt.Sprintf("%d binding(s)", len(pol.Subjects))),
						value(en),
					},
					activate: func() { openPolicyEditor(&pol) },
				})
			}
			polList.set(rows)
		})
	}

	// Bulk account actions
	runBulkAcct := func(action string) {
		sel := acctList.selection.selected(acctList.sourceKeys())
		if len(sel) == 0 {
			dialog.ShowInformation("Select accounts", "Select one or more accounts first.", b.Window)
			return
		}
		dialog.ShowConfirm("Bulk Account Action", fmt.Sprintf("Apply '%s' to %d selected account(s)?", action, len(sel)), func(ok bool) {
			if !ok {
				return
			}
			var outcomes []protocol.BulkAccountOutcome
			b.request("POST", "/iam/accounts/bulk", protocol.BulkAccountRequest{Usernames: sel, Action: action}, &outcomes, func() {
				okCnt := 0
				for _, o := range outcomes {
					if o.OK {
						okCnt++
					}
				}
				acctStatus.SetText(fmt.Sprintf("Bulk %s: %d/%d succeeded", action, okCnt, len(outcomes)))
				reloadAll()
			})
		}, b.Window)
	}

	acctBar := container.NewVBox(acctSearch, container.NewHScroll(container.NewHBox(
		primary("New account", theme.ContentAddIcon(), b.user),
		widget.NewButton("Enable", func() { runBulkAcct("enable") }),
		widget.NewButton("Disable", func() { runBulkAcct("disable") }),
		widget.NewButton("Suspend", func() { runBulkAcct("suspend") }),
		widget.NewButton("Revoke Sessions", func() { runBulkAcct("revoke_sessions") }),
		widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), reloadAll),
	)))

	grpBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		primary("New group", theme.ContentAddIcon(), func() { openGroupEditor(nil) }),
		widget.NewButton("Add member", func() {
			sel := grpList.selection.selected(grpList.sourceKeys())
			if len(sel) != 1 {
				return
			}
			userE := widget.NewEntry()
			dialog.ShowForm("Add Member to Group", "Add", "Cancel", []*widget.FormItem{widget.NewFormItem("Username", userE)}, func(ok bool) {
				if ok && strings.TrimSpace(userE.Text) != "" {
					b.request("POST", "/iam/groups/"+sel[0]+"/members", map[string]string{"Username": strings.TrimSpace(userE.Text)}, nil, reloadAll)
				}
			}, b.Window)
		}),
		widget.NewButton("Assign role", func() {
			sel := grpList.selection.selected(grpList.sourceKeys())
			if len(sel) != 1 || len(roles) == 0 {
				return
			}
			names := []string{}
			idMap := map[string]int64{}
			for _, r := range roles {
				names = append(names, r.Name)
				idMap[r.Name] = r.ID
			}
			rSel := widget.NewSelect(names, nil)
			rSel.SetSelected(names[0])
			dialog.ShowForm("Assign Role to Group", "Assign", "Cancel", []*widget.FormItem{widget.NewFormItem("Role", rSel)}, func(ok bool) {
				if ok {
					b.request("POST", "/iam/groups/"+sel[0]+"/roles", protocol.RoleAssignment{RoleID: idMap[rSel.Selected], ScopeType: "global"}, nil, reloadAll)
				}
			}, b.Window)
		}),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			sel := grpList.selection.selected(grpList.sourceKeys())
			if len(sel) != 1 {
				return
			}
			b.request("DELETE", "/iam/groups/"+sel[0], nil, nil, reloadAll)
		}),
	), grpSearch)

	roleBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		primary("New role", theme.ContentAddIcon(), func() { openRoleEditor(nil) }),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			sel := roleList.selection.selected(roleList.sourceKeys())
			if len(sel) != 1 {
				return
			}
			b.request("DELETE", "/iam/roles/"+sel[0], nil, nil, reloadAll)
		}),
	), roleSearch)

	polBar := container.NewBorder(nil, nil, nil, container.NewHBox(
		primary("New policy", theme.ContentAddIcon(), func() { openPolicyEditor(nil) }),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			sel := polList.selection.selected(polList.sourceKeys())
			if len(sel) != 1 {
				return
			}
			b.request("DELETE", "/iam/policies/"+sel[0], nil, nil, reloadAll)
		}),
	), polSearch)

	simTab := container.NewBorder(
		container.NewVBox(
			heading("Permission Simulator"),
			widget.NewForm(
				widget.NewFormItem("Account", simUserSel),
				widget.NewFormItem("Permission", simPermSel),
				widget.NewFormItem("Scope Type", simScopeSel),
				widget.NewFormItem("Scope ID", simScopeIDE),
			),
			container.NewHBox(runSimBtn, layout.NewSpacer()),
		),
		nil, nil, nil,
		simOut,
	)

	tabs := container.NewAppTabs(
		container.NewTabItem("Accounts", container.NewPadded(container.NewBorder(acctBar, acctStatus, nil, nil, acctList.Container))),
		container.NewTabItem("Account Groups", container.NewPadded(container.NewBorder(grpBar, nil, nil, nil, grpList.Container))),
		container.NewTabItem("Roles", container.NewPadded(container.NewBorder(roleBar, nil, nil, nil, roleList.Container))),
		container.NewTabItem("Policies", container.NewPadded(container.NewBorder(polBar, nil, nil, nil, polList.Container))),
		container.NewTabItem("Simulator", container.NewPadded(simTab)),
	)
	b.refreshIAM = reloadAll
	reloadAll()
	return tabs
}
