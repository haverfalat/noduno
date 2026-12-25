package iam

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (v *iamView) simulatorTab() fyne.CanvasObject {
	simScopeSel := widget.NewSelect([]string{"global", "device_group", "device"}, nil)
	simScopeSel.SetSelected("global")
	simScopeIDE := widget.NewEntry()
	simScopeIDE.SetPlaceHolder("Optional Scope ID (e.g. group name or device ID)")
	simOut := widget.NewMultiLineEntry()
	simOut.SetMinRowsVisible(8)
	simOut.SetPlaceHolder("Run a simulation to inspect how roles, nested groups, and policies evaluate…")

	runSimBtn := ui.Primary("Simulate Decision", theme.MediaPlayIcon(), func() {
		if v.simUserSel.Selected == "" || v.simPermSel.Selected == "" {
			return
		}
		var dec protocol.EffectiveDecision
		v.b.Request("POST", "/iam/simulate", protocol.SimulateRequest{
			Username: v.simUserSel.Selected, Permission: v.simPermSel.Selected,
			ScopeType: simScopeSel.Selected, ScopeID: strings.TrimSpace(simScopeIDE.Text),
		}, &dec, func() {
			verdict := "DENIED"
			if dec.Allowed {
				verdict = "ALLOWED"
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "Verdict: %s\n", verdict)
			fmt.Fprintf(&sb, "Account: %s\nPermission: %s\nScope: %s (%s)\n", v.simUserSel.Selected, dec.Permission, dec.ScopeType, dec.ScopeID)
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

	return container.NewBorder(
		container.NewVBox(
			ui.Heading("Permission Simulator"),
			widget.NewForm(
				widget.NewFormItem("Account", v.simUserSel),
				widget.NewFormItem("Permission", v.simPermSel),
				widget.NewFormItem("Scope Type", simScopeSel),
				widget.NewFormItem("Scope ID", simScopeIDE),
			),
			container.NewHBox(runSimBtn, layout.NewSpacer()),
		),
		nil, nil, nil,
		simOut,
	)
}
