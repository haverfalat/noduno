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

	"noduno/internal/actions"
	"noduno/internal/protocol"
)

func (b *dashboard) selectedDevices() []protocol.Device {
	if b.devices == nil {
		return nil
	}
	keys := b.devices.recordList.selection.selected(b.devices.recordList.sourceKeys())
	if len(keys) == 0 {
		return nil
	}
	want := map[int64]bool{}
	for _, k := range keys {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil {
			want[id] = true
		}
	}
	var out []protocol.Device
	for _, d := range b.data.Devices {
		if want[d.ID] {
			out = append(out, d)
		}
	}
	return out
}

// targetDevices returns explicitly selected devices, or all currently listed
// (group-filtered + search-filtered) devices when nothing is selected.
func (b *dashboard) targetDevices() []protocol.Device {
	if sel := b.selectedDevices(); len(sel) > 0 {
		return sel
	}
	if b.devices != nil && len(b.devices.rows) > 0 {
		return append([]protocol.Device(nil), b.devices.rows...)
	}
	return nil
}

func (b *dashboard) openBulkActionDialog(action bulkAction, targets []protocol.Device) {
	if len(targets) == 0 {
		return
	}
	// Pre-validate targets so operator sees exact impact before running.
	var eligible, skipped, unsupported int
	var targetLines []string
	for _, d := range targets {
		st, msg := b.bulk.validateTarget(b, action, d)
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
				dialog.ShowFileOpen(func(r fyne.URIReadCloser, err error) {
					if err == nil && r != nil {
						if browserServer() != "" {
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
			if browserServer() != "" && action.ID == "files.download" && field.Key == "local_dir" {
				fieldGetters[field.Key] = func() string { return "Browser downloads" }
				form.Append(field.Label, widget.NewLabel("Browser downloads"))
				continue
			}
			e := widget.NewEntry()
			e.SetPlaceHolder(field.Placeholder)
			e.SetText(field.Default)
			browse := widget.NewButton("Browse…", func() {
				dialog.ShowFolderOpen(func(u fyne.ListableURI, err error) {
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
		content.Add(widget.NewCard("Live Notification Preview", "", previewLabel))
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
			dialog.ShowInformation("Invalid input", err.Error(), windowForObject(summary, b))
			return
		}
		job := b.bulk.Start(b, action, targets, params)
		b.openBulkJobMonitor(job)
	}, b)
	fitDialog(dlg, b.Window, 620, 520)
	dlg.Show()
}

func (b *dashboard) openBulkJobMonitor(job *bulkJob) {
	win := fyne.CurrentApp().NewWindow(fmt.Sprintf("Bulk Job #%s, %s, Noduno", job.ID, job.Action.Name))
	bar := widget.NewProgressBar()
	summary := widget.NewLabel("")
	search := newSearch("Filter target results", nil)
	list := newRecordList([]string{"Device", "OS", "State", "Attempts", "Duration", "Result"}, "No targets")
	search.OnChanged = func(q string) { list.filter(q) }

	detailLabel := widget.NewMultiLineEntry()
	detailLabel.SetPlaceHolder("Select a target row to inspect full output or error details…")

	refresh := func() {
		c := job.counts()
		done := c.Succeeded + c.Failed + c.Skipped + c.Unsupported
		if c.Total > 0 {
			bar.SetValue(float64(done) / float64(c.Total))
		}
		summary.SetText(fmt.Sprintf("%s, Total %d | OK %d | Failed %d | Running %d | Pending %d | Skipped %d | Unsupported %d",
			job.overallStatus(), c.Total, c.Succeeded, c.Failed, c.Running, c.Pending, c.Skipped, c.Unsupported))

		job.mu.Lock()
		var rows []record
		for _, r := range job.Results {
			res := r
			stCell := value(res.State.Label())
			switch res.State {
			case stateSucceeded:
				stCell.importance = widget.SuccessImportance
			case stateFailed, stateTimedOut, stateCancelled:
				stCell.importance = widget.DangerImportance
			case stateRunning:
				stCell.importance = widget.WarningImportance
			}
			dur := ""
			if res.Duration > 0 {
				dur = res.Duration.Round(10 * 1e6).String()
			}
			rows = append(rows, record{
				key: strconv.FormatInt(res.Device.ID, 10),
				cells: []cell{
					value(res.Device.Host),
					value(platform(res.Device.OS)),
					stCell,
					value(strconv.Itoa(res.Attempts)),
					value(dur),
					value(res.Message),
				},
				activate: func() {
					detailLabel.SetText(fmt.Sprintf("Device: %s (%s)\nState: %s\nMessage: %s\n\nOutput:\n%s",
						res.Device.Host, platform(res.Device.OS), res.State, res.Message, res.Output))
				},
			})
		}
		job.mu.Unlock()
		list.set(rows)
	}

	job.mu.Lock()
	job.onUpdate = func() { fyne.Do(refresh) }
	job.mu.Unlock()
	win.SetOnClosed(func() {
		job.mu.Lock()
		job.onUpdate = nil
		job.mu.Unlock()
	})

	cancelBtn := widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), job.Cancel)
	retryBtn := widget.NewButtonWithIcon("Retry Failed", theme.ViewRefreshIcon(), func() { b.bulk.RetryFailed(b, job) })
	exportBtn := widget.NewButton("Copy CSV", func() {
		var lines []string
		lines = append(lines, "Device,OS,State,Attempts,Duration,Message")
		job.mu.Lock()
		for _, r := range job.Results {
			lines = append(lines, fmt.Sprintf("%s,%s,%s,%d,%s,%s",
				r.Device.Host, platform(r.Device.OS), r.State, r.Attempts, r.Duration, strings.ReplaceAll(r.Message, ",", ";")))
		}
		job.mu.Unlock()
		fyne.CurrentApp().Clipboard().SetContent(strings.Join(lines, "\n"))
	})

	top := container.NewVBox(
		container.NewHBox(heading(job.Action.Name), layout.NewSpacer(), retryBtn, cancelBtn, exportBtn),
		bar,
		summary,
		search,
	)
	split := container.NewVSplit(list.Container, detailLabel)
	split.Offset = 0.68
	win.SetContent(container.NewPadded(container.NewBorder(top, nil, nil, nil, split)))
	win.Resize(fyne.NewSize(920, 600))
	refresh()
	win.Show()
}

func (b *dashboard) bulkJobsPage() fyne.CanvasObject {
	list := newRecordList([]string{"Job ID", "Action", "Category", "Started", "Status", "Targets"}, "No bulk jobs have been run in this session")
	refresh := func() {
		b.bulk.mu.Lock()
		jobs := append([]*bulkJob(nil), b.bulk.jobs...)
		b.bulk.mu.Unlock()
		var rows []record
		for _, j := range jobs {
			job := j
			c := job.counts()
			rows = append(rows, record{
				key: job.ID,
				cells: []cell{
					value(job.ID),
					value(job.Action.Name),
					value(job.Action.Category),
					value(job.Started.Format("15:04:05")),
					value(job.overallStatus()),
					value(fmt.Sprintf("%d ok / %d err / %d total", c.Succeeded, c.Failed, c.Total)),
				},
				activate: func() { b.openBulkJobMonitor(job) },
			})
		}
		list.set(rows)
	}
	b.bulk.mu.Lock()
	b.bulk.onChange = func() { fyne.Do(refresh) }
	b.bulk.mu.Unlock()
	top := container.NewHBox(heading("Bulk Execution History"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), refresh))
	refresh()
	return container.NewPadded(container.NewBorder(top, nil, nil, nil, list.Container))
}

func (b *dashboard) buildBulkToolbar() (*fyne.Container, func()) {
	countLabel := heading("Listed: 0")
	bar := container.NewHBox(countLabel)

	actions := bulkRegistry()
	catOrder := []string{"Commands", "Media", "Files", "Notifications", "System", "Services", "Processes", "Diagnostics", "Software", "Configuration", "Agent", "Export"}

	// Pre-build toolbar buttons once so row selection clicks never reallocate widgets.
	for _, cat := range catOrder {
		var catActions []bulkAction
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
				b.openBulkActionDialog(act, b.targetDevices())
			}))
		}
		var btn *widget.Button
		btn = widget.NewButton(cat, func() {
			m := widget.NewPopUpMenu(fyne.NewMenu("", menuItems...), b.Canvas())
			m.ShowAtPosition(fyne.CurrentApp().Driver().AbsolutePositionForObject(btn).Add(fyne.NewPos(0, btn.Size().Height)))
		})
		bar.Add(btn)
	}

	lockBtn := widget.NewButtonWithIcon("Restrictions / Lock", theme.WarningIcon(), func() {
		b.openBatchLockDialog(b.Window, b.targetDevices())
	})
	demoBtn := widget.NewButtonWithIcon("Cast Screen", theme.MediaPlayIcon(), func() {
		b.openDemoCastDialog(b.Window, b.targetDevices())
	})
	broadcastBtn := widget.NewButtonWithIcon("Broadcast Audio", theme.VolumeUpIcon(), func() {
		b.openBroadcastAudioDialog(b.Window, b.targetDevices())
	})
	mediaBtn := widget.NewButtonWithIcon("Broadcast Media", theme.MediaPlayIcon(), func() {
		b.openBroadcastMediaDialog(b.Window, b.targetDevices())
	})
	websitesBtn := widget.NewButtonWithIcon("Websites", theme.SearchIcon(), func() {
		b.showWebsitesFor(b.Window, b.targetDevices())
	})
	var clearBtn *widget.Button
	clearBtn = widget.NewButtonWithIcon("Clear", theme.CancelIcon(), func() {
		if b.devices != nil {
			b.devices.recordList.selection.keys = map[string]bool{}
			b.devices.recordList.list.Refresh()
			b.syncGridSelectionBorders()
			if b.syncBulk != nil {
				b.syncBulk()
			}
		}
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
		sel := len(b.selectedDevices())
		if sel > 0 {
			countLabel.SetText(fmt.Sprintf("%d selected", sel))
			clearBtn.Show()
		} else {
			listed := 0
			if b.devices != nil {
				listed = len(b.devices.rows)
			}
			countLabel.SetText(fmt.Sprintf("Listed: %d", listed))
			clearBtn.Hide()
		}
	}

	return bar, syncBar
}
