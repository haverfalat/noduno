package iam

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (v *iamView) accountEffectiveTab(a protocol.IAMAccount) (fyne.CanvasObject, func()) {
	b := v.b
	effList := ui.NewRecordList([]string{"Permission", "Result", "Sources / Restrictions"}, "Loading effective permissions…")
	effSearch := ui.NewSearch("Filter permissions", func(q string) { effList.Filter(q) })
	effScopeOpts := []string{"global"}
	for _, dg := range b.Data().Groups {
		effScopeOpts = append(effScopeOpts, "device_group:"+dg.Name)
	}
	for _, dev := range b.Data().Devices {
		effScopeOpts = append(effScopeOpts, fmt.Sprintf("device:%d (%s)", dev.ID, dev.Host))
	}
	effScopeSel := widget.NewSelect(effScopeOpts, nil)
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
		b.Request("GET", "/iam/accounts/"+a.Username+"/effective"+q, nil, &decs, func() {
			var rows []ui.Record
			for _, d := range decs {
				res := ui.Cell{Text: "DENIED", Importance: widget.DangerImportance}
				if d.Allowed {
					res = ui.Cell{Text: "ALLOWED", Importance: widget.SuccessImportance}
				}
				why := d.Reason
				if len(d.Sources) > 0 {
					why = strings.Join(d.Sources, "; ")
				}
				if len(d.Restrictions) > 0 {
					why = "RESTRICTED: " + strings.Join(d.Restrictions, "; ")
				}
				rows = append(rows, ui.Record{Key: d.Permission, Cells: []ui.Cell{ui.Value(d.Permission), res, ui.Value(why)}})
			}
			effList.Set(rows)
		})
	}
	effScopeSel.OnChanged = func(string) { loadEff() }

	effHint := widget.NewLabel("Select 'global' or a specific 'device_group:...' / 'device:...' scope to inspect effective permissions.")
	effHint.Wrapping = fyne.TextWrapWord
	effTab := container.NewBorder(
		container.NewVBox(
			container.NewBorder(nil, nil, nil, container.NewHBox(effScopeSel, widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), loadEff)), effSearch),
			effHint,
		),
		nil, nil, nil, effList.Container,
	)
	return effTab, loadEff
}
