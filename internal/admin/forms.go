package admin

import (
	"encoding/base64"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *dashboard) invite(group string) {
	var code string
	b.request("POST", "/invite", group, &code, func() {
		field := widget.NewEntry()
		field.SetText(code)
		copyStatus := widget.NewLabel("Single-use enrollment token (valid for 10 minutes)")
		copyBtn := primary("Copy Token", theme.ContentCopyIcon(), func() {
			fyne.CurrentApp().Clipboard().SetContent(code)
			copyStatus.SetText("Copied enrollment token to clipboard")
		})
		baseURL := strings.TrimRight(b.api.Server, "/")
		urlField := widget.NewEntry()
		urlField.SetText(baseURL + "/" + group + "/windows/amd64")
		copyURLBtn := widget.NewButtonWithIcon("Copy URL", theme.ContentCopyIcon(), func() {
			fyne.CurrentApp().Clipboard().SetContent(urlField.Text)
			copyStatus.SetText("Copied group installer URL to clipboard")
		})
		body := container.NewVBox(
			widget.NewLabelWithStyle("Enrollment Token", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			container.NewBorder(nil, nil, nil, copyBtn, field),
			widget.NewLabelWithStyle("Direct Group Installer URL (change OS/arch as needed)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			container.NewBorder(nil, nil, nil, copyURLBtn, urlField),
			copyStatus,
		)
		dlg := dialog.NewCustom("Enroll Device ("+group+")", "Close", body, b)
		fitDialog(dlg, b.Window, 580, 260)
		dlg.Show()
	})
}

func (b *dashboard) save(path string, in any) {
	b.request("POST", path, in, nil, func() {
		b.refresh()
		dialog.ShowInformation("Noduno", "Saved", b)
	})
}

func (b *dashboard) group() {
	name := widget.NewEntry()
	name.SetPlaceHolder("e.g. Lab, Office, Engineering")
	dlg := dialog.NewForm("New group", "Create", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name)}, func(ok bool) {
		if !ok {
			return
		}
		groupName := strings.TrimSpace(name.Text)
		if groupName == "" {
			return
		}
		b.request("POST", "/groups", groupName, nil, func() {
			b.refresh()
			dialog.ShowConfirm(
				"Group Created: "+groupName,
				"Next step: create an Agent Profile for \""+groupName+"\" to configure activity logging (Applications, Disk Activity, Screenshots) and download preconfigured installers.\n\nCreate an Agent Profile now?",
				func(createNow bool) {
					if createNow {
						b.openProfileEditorForGroup(groupName)
					}
				},
				b,
			)
		})
	}, b)
	fitDialog(dlg, b.Window, 440, 200)
	dlg.Show()
}

func (b *dashboard) user() {
	user, password := widget.NewEntry(), widget.NewPasswordEntry()
	password.SetPlaceHolder("12 to 72 bytes")
	dialog.ShowForm("New account", "Create", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Username", user), widget.NewFormItem("Password", password),
	}, func(ok bool) {
		if ok {
			b.save("/users", protocol.Login{Username: user.Text, Password: password.Text})
		}
	}, b)
}

func (b *dashboard) changeOwnPassword() {
	cur := widget.NewPasswordEntry()
	next := widget.NewPasswordEntry()
	confirm := widget.NewPasswordEntry()
	next.SetPlaceHolder("12 to 72 bytes")
	confirm.SetPlaceHolder("Repeat new password")
	dialog.ShowForm("Change Password", "Update", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Current password", cur),
		widget.NewFormItem("New password", next),
		widget.NewFormItem("Confirm password", confirm),
	}, func(ok bool) {
		if !ok {
			return
		}
		if next.Text != confirm.Text {
			dialog.ShowInformation("Change Password", "New password and confirmation do not match.", b)
			return
		}
		if len(next.Text) < 12 || len(next.Text) > 72 {
			dialog.ShowInformation("Change Password", "Password must be 12 to 72 bytes.", b)
			return
		}
		payload := map[string]string{
			"current_password": cur.Text,
			"new_password":     next.Text,
		}
		newPW := next.Text
		go func() {
			err := b.api.Do("POST", "/me/password", payload, nil)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, b)
					return
				}
				if app := fyne.CurrentApp(); app != nil {
					prefs := app.Preferences()
					if prefs.BoolWithFallback("remember_password", false) {
						prefs.SetString("saved_password", base64.StdEncoding.EncodeToString([]byte(newPW)))
					}
				}
				if b.status != nil {
					b.status.SetText("Password updated")
				}
				dialog.ShowInformation("Password Updated", "Your password has been changed.", b)
			})
		}()
	}, b)
}

func (b *dashboard) access(username string) {
	if len(b.data.Groups) == 0 {
		dialog.ShowInformation("Group access", "Create a group first.", b)
		return
	}
	var names []string
	for _, g := range b.data.Groups {
		names = append(names, g.Name)
	}
	role := widget.NewSelect([]string{"viewer", "operator", "none"}, nil)
	group := widget.NewSelect(names, func(name string) {
		role.SetSelected("none")
		for _, grant := range b.data.Grants {
			if grant.Username == username && grant.Group == name {
				role.SetSelected(grant.Role)
				break
			}
		}
	})
	group.SetSelected(names[0])
	dialog.ShowForm("Group access, "+username, "Save", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Group", group), widget.NewFormItem("Role", role),
	}, func(ok bool) {
		if ok {
			b.save("/access", protocol.Grant{Username: username, Group: group.Selected, Role: role.Selected})
		}
	}, b)
}
