package bulk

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

	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/ui"
	"noduno/pkg/core/actions"
	"noduno/pkg/protocol"
)

func (b *Handler) openBulkActionDialog(action Action, targets []protocol.Device) {
	if len(targets) == 0 {
		return
	}

	var eligible, skipped, unsupported int
	var targetLines []string
	for _, d := range targets {
		st, msg := b.Engine.validateTarget(b, action, d)
		switch st {
		case stateQueued:
			eligible++
		case stateSkipped:
			skipped++
		case stateUnsupported:
			unsupported++
		}
		targetLines = append(targetLines, fmt.Sprintf("%s (%s): %s", d.Host, platform(d.OS), msg))
	}

	summary := widget.NewLabel(fmt.Sprintf("%s\nTargets: %d selected (%d ready, %d skipped, %d unsupported)",
		action.Description, len(targets), eligible, skipped, unsupported))
	summary.Wrapping = fyne.TextWrapWord

	fieldGetters := map[string]func() string{}
	fieldSetters := map[string]func(string){}
	form := widget.NewForm()

	var previewLabel *widget.Label
	if action.ID == "notify.popup" {
		previewLabel = widget.NewLabel("")
		previewLabel.Wrapping = fyne.TextWrapWord
	}
	updatePreview := func() {
		if previewLabel == nil {
			return
		}
		get := func(k string) string {
			if fn := fieldGetters[k]; fn != nil {
				return fn()
			}
			return ""
		}
		t := get("title")
		m := get("message")
		ic := get("icon")
		btns := get("buttons")
		previewLabel.SetText(fmt.Sprintf("[%s] %s\n%s\nButtons: %s", strings.ToUpper(ic), t, m, btns))
	}

	for _, f := range action.Params {
		field := f
		switch field.Kind {
		case actions.ParamMultiline:
			e := widget.NewMultiLineEntry()
			e.SetMinRowsVisible(3)
			e.SetPlaceHolder(field.Placeholder)
			e.SetText(field.Default)
			e.OnChanged = func(string) { updatePreview() }
			fieldGetters[field.Key] = func() string { return e.Text }
			fieldSetters[field.Key] = e.SetText
			form.Append(field.Label, e)
		case actions.ParamSelect:
			sel := widget.NewSelect(field.Options, func(val string) {
				if field.Key == "template" {
					if tpl, ok := actions.NotificationTemplates[val]; ok {
						if set, ok := fieldSetters["title"]; ok {
							set(tpl.Title)
						}
						if set, ok := fieldSetters["message"]; ok {
							set(tpl.Message)
						}
						if set, ok := fieldSetters["icon"]; ok {
							set(tpl.Icon)
						}
						if set, ok := fieldSetters["buttons"]; ok {
							set(strings.Join(tpl.Buttons, ", "))
						}
						if set, ok := fieldSetters["timeout"]; ok {
							set(strconv.Itoa(tpl.TimeoutSec))
						}
					}
				}
				updatePreview()
			})
			sel.SetSelected(field.Default)
			fieldGetters[field.Key] = func() string { return sel.Selected }
			fieldSetters[field.Key] = sel.SetSelected
			form.Append(field.Label, sel)
		case actions.ParamBool:
			chk := widget.NewCheck("", nil)
			chk.SetChecked(field.Default == "true")
			fieldGetters[field.Key] = func() string {
				if chk.Checked {
					return "true"
				}
				return "false"
			}
			fieldSetters[field.Key] = func(v string) { chk.SetChecked(v == "true") }
			form.Append(field.Label, chk)
		case actions.ParamFile:
			e := widget.NewEntry()
			e.SetPlaceHolder(field.Placeholder)
			e.SetText(field.Default)
			browse := widget.NewButton("Browse…", func() {
				ui.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
					if err == nil && r != nil {
						if adminplatform.BrowserServer() != "" {
							e.SetText(r.URI().String())
						} else {
							e.SetText(r.URI().Path())
						}
						_ = r.Close()
					}
				}, b)
			})
			fieldGetters[field.Key] = func() string { return e.Text }
			fieldSetters[field.Key] = e.SetText
			form.Append(field.Label, container.NewBorder(nil, nil, nil, browse, e))
		case actions.ParamFolder:
			if adminplatform.BrowserServer() != "" && action.ID == "files.download" && field.Key == "local_dir" {
				fieldGetters[field.Key] = func() string { return "Browser downloads" }
				form.Append(field.Label, widget.NewLabel("Browser downloads"))
				continue
			}
			e := widget.NewEntry()
			e.SetPlaceHolder(field.Placeholder)
			e.SetText(field.Default)
			browse := widget.NewButton("Browse…", func() {
				ui.ShowFolderOpen(func(u fyne.ListableURI, err error) {
					if err == nil && u != nil {
						e.SetText(u.Path())
					}
				}, b)
			})
			fieldGetters[field.Key] = func() string { return e.Text }
			fieldSetters[field.Key] = e.SetText
			form.Append(field.Label, container.NewBorder(nil, nil, nil, browse, e))
		default:
			e := widget.NewEntry()
			e.SetPlaceHolder(field.Placeholder)
			e.SetText(field.Default)
			e.OnChanged = func(string) { updatePreview() }
			fieldGetters[field.Key] = func() string { return e.Text }
			fieldSetters[field.Key] = e.SetText
			form.Append(field.Label, e)
		}
	}
	updatePreview()

	targetsBox := widget.NewLabel(strings.Join(targetLines, "\n"))
	targetsBox.Wrapping = fyne.TextWrapWord

	content := container.NewVBox(summary)
	if action.Destructive {
		warn := widget.NewLabel("WARNING: This is a destructive operation. Review all selected targets carefully.")
		warn.Importance = widget.DangerImportance
		content.Add(warn)
	}
	if len(action.Params) > 0 {
		content.Add(form)
	}
	if previewLabel != nil {
		content.Add(ui.PanelCard("Live Notification Preview", "", previewLabel))
	}
	content.Add(widget.NewAccordion(widget.NewAccordionItem(fmt.Sprintf("Target validation (%d)", len(targets)), targetsBox)))

	confirmText := "Run on " + strconv.Itoa(len(targets)) + " target(s)"
	if action.Destructive {
		confirmText = "Confirm & Execute"
	}
	dlg := dialog.NewCustomConfirm(action.Name, confirmText, "Cancel", container.NewVScroll(content), func(ok bool) {
		if !ok {
			return
		}
		params := map[string]string{}
		for _, f := range action.Params {
			params[f.Key] = strings.TrimSpace(fieldGetters[f.Key]())
		}
		if err := actions.ValidateParams(action.ID, params); err != nil {
			dialog.ShowInformation("Invalid input", err.Error(), b.WindowForObject(summary, b))
			return
		}
		job := b.Engine.Start(b, action, targets, params)
		b.openBulkJobMonitor(job)
	}, b)
	ui.FitDialog(dlg, b.Window, 620, 520)
	dlg.Show()
}

func (b *Handler) buildBulkToolbar() (*fyne.Container, func()) {
	countLabel := ui.Heading("Listed: 0")
	bar := container.New(layout.NewRowWrapLayoutWithCustomPadding(6, 4), countLabel)

	actions := Registry()
	catOrder := []string{"Commands", "Media", "Files", "Notifications", "System", "Services", "Processes", "Diagnostics", "Software", "Configuration", "Agent", "Export"}

	for _, cat := range catOrder {
		var catActions []Action
		for _, a := range actions {
			if a.Category == cat {
				catActions = append(catActions, a)
			}
		}
		if len(catActions) == 0 {
			continue
		}
		var menuItems []*fyne.MenuItem
		for _, a := range catActions {
			act := a
			menuItems = append(menuItems, fyne.NewMenuItem(act.Name, func() {
				b.openBulkActionDialog(act, b.TargetDevices())
			}))
		}
		var btn *widget.Button
		btn = widget.NewButton(cat, func() {
			m := widget.NewPopUpMenu(fyne.NewMenu("", menuItems...), b.Window.Canvas())
			m.ShowAtPosition(fyne.CurrentApp().Driver().AbsolutePositionForObject(btn).Add(fyne.NewPos(0, btn.Size().Height)))
		})
		bar.Add(btn)
	}

	lockBtn := widget.NewButtonWithIcon("Restrictions / Lock", theme.WarningIcon(), func() {
		b.OpenBatchLockDialog(b.Window, b.TargetDevices())
	})
	demoBtn := widget.NewButtonWithIcon("Cast Screen", theme.MediaPlayIcon(), func() {
		b.OpenDemoCastDialog(b.Window, b.TargetDevices())
	})
	broadcastBtn := widget.NewButtonWithIcon("Broadcast Audio", theme.VolumeUpIcon(), func() {
		b.OpenBroadcastAudioDialog(b.Window, b.TargetDevices())
	})
	mediaBtn := widget.NewButtonWithIcon("Broadcast Media", theme.MediaPlayIcon(), func() {
		b.OpenBroadcastMediaDialog(b.Window, b.TargetDevices())
	})
	websitesBtn := widget.NewButtonWithIcon("Websites", theme.SearchIcon(), func() {
		b.ShowWebsitesFor(b.Window, b.TargetDevices())
	})
	var clearBtn *widget.Button
	clearBtn = widget.NewButtonWithIcon("Clear", theme.CancelIcon(), func() {
		b.ClearDeviceSelection()
	})
	clearBtn.Importance = widget.LowImportance
	clearBtn.Hide()
	bar.Add(lockBtn)
	bar.Add(demoBtn)
	bar.Add(broadcastBtn)
	bar.Add(mediaBtn)
	bar.Add(websitesBtn)
	bar.Add(clearBtn)

	syncBar := func() {
		sel := len(b.SelectedDevices())
		if sel > 0 {
			countLabel.SetText(fmt.Sprintf("%d selected", sel))
			clearBtn.Show()
		} else {
			countLabel.SetText(fmt.Sprintf("Listed: %d", b.ListedDeviceCount()))
			clearBtn.Hide()
		}
	}

	return bar, syncBar
}
