package iam

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (v *iamView) accountProfileTab(a protocol.IAMAccount, loadEff func()) fyne.CanvasObject {
	b := v.b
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

	profileStatus := widget.NewLabel("")
	profileStatus.Wrapping = fyne.TextWrapWord
	saveBtn := ui.Primary("Save Account", theme.ConfirmIcon(), func() {
		adm := adminChk.Checked
		profileStatus.SetText("Saving account...")
		b.Request("PUT", "/iam/accounts/"+a.Username, protocol.IAMAccountUpdate{
			DisplayName: dispE.Text, Email: emailE.Text, Status: statusSel.Selected, Notes: notesE.Text, Admin: &adm,
		}, nil, func() {
			profileStatus.SetText("Account saved.")
			v.reloadAll()
			loadEff()
		})
	})
	revokeBtn := widget.NewButton("Revoke Sessions", func() {
		b.Request("POST", "/iam/accounts/"+a.Username+"/revoke-sessions", nil, nil, func() {
			profileStatus.SetText("All active sessions revoked.")
			v.reloadAll()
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
			b.Request("POST", "/users/"+a.Username+"/password", map[string]string{"new_password": newPW.Text}, nil, func() {
				dialog.ShowInformation("Password Reset", "Updated password for "+a.Username, b.Window)
			})
		}, b.Window)
	})

	return container.NewVScroll(container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("Display Name", dispE),
			widget.NewFormItem("Email", emailE),
			widget.NewFormItem("Status", statusSel),
			widget.NewFormItem("Notes", notesE),
			widget.NewFormItem("Privilege", adminChk),
		),
		container.NewHScroll(container.NewHBox(saveBtn, resetPWBtn, revokeBtn)),
		profileStatus,
	))
}
