package sysmgmt

import (
	"encoding/json"
	"fmt"
	adminfiles "noduno/internal/admin/files"
	"noduno/internal/admin/ui"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/core/actions"
	"noduno/pkg/protocol"
)

func (b *Handler) schedulerPage() fyne.CanvasObject {
	jobList := ui.NewRecordList([]string{"ID", "Schedule", "Action", "Pattern", "Timezone", "Status", "Runs", "Next Run (UTC)"}, "No scheduled tasks configured")
	runList := ui.NewRecordList([]string{"Started (UTC)", "Job", "Status", "Summary"}, "No scheduled executions recorded yet")
	status := widget.NewLabel("Persistent server-side scheduler survives restarts and handles offline devices safely.")

	var jobs []protocol.ScheduledJob
	var reload func()
	reload = func() {
		b.Request("GET", "/schedules", nil, &jobs, func() {
			var rows []ui.Record
			for _, j := range jobs {
				st := ui.Value(j.Status)
				if j.Status == "active" {
					st.Importance = widget.SuccessImportance
				} else if j.Status == "paused" {
					st.Importance = widget.WarningImportance
				}
				rows = append(rows, ui.Record{
					Key: fmt.Sprint(j.ID),
					Cells: []ui.Cell{
						ui.Value(fmt.Sprint(j.ID)),
						ui.Value(j.Name),
						ui.Value(j.ActionID),
						ui.Value(j.ScheduleType + ": " + j.ScheduleExpr),
						ui.Value(j.Timezone),
						st,
						ui.Value(strconv.Itoa(j.RunCount)),
						ui.Value(j.NextRunAt),
					},
				})
			}
			jobList.Set(rows)
			status.SetText(fmt.Sprintf("%d schedule(s), Updated %s", len(jobs), time.Now().Format("15:04:05")))
		})
		var runs []protocol.ScheduledRun
		b.Request("GET", "/schedules/runs", nil, &runs, func() {
			var rows []ui.Record
			for _, r := range runs {
				st := ui.Value(r.Status)
				if r.Status == "succeeded" {
					st.Importance = widget.SuccessImportance
				} else if r.Status == "failed" {
					st.Importance = widget.DangerImportance
				} else if r.Status == "partial" {
					st.Importance = widget.WarningImportance
				}
				rows = append(rows, ui.Record{
					Key:   fmt.Sprint(r.ID),
					Cells: []ui.Cell{ui.Value(r.StartedAt), ui.Value(r.JobName), st, ui.Value(r.Summary)},
				})
			}
			runList.Set(rows)
		})
	}

	openCreate := func() {
		nameE, exprE, tzE, grpE, maxE := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
		exprE.SetText("1h")
		tzE.SetText("UTC")
		maxE.SetText("0")

		schedActions := actions.Scheduleable()
		var remoteActions []actions.ActionDef
		if b.API.Do("GET", "/actions?scheduleable=true", nil, &remoteActions) == nil && len(remoteActions) > 0 {
			schedActions = remoteActions
		}
		actOpts := make([]string, 0, len(schedActions))
		actByLabel := map[string]actions.ActionDef{}
		for _, a := range schedActions {
			lbl := fmt.Sprintf("[%s] %s (%s)", a.Category, a.Name, a.ID)
			actOpts = append(actOpts, lbl)
			actByLabel[lbl] = a
		}

		paramBox := container.NewVBox()
		fieldGetters := map[string]func() string{}
		rebuildParams := func(label string) {
			paramBox.Objects = nil
			fieldGetters = map[string]func() string{}
			act, ok := actByLabel[label]
			if !ok || len(act.Params) == 0 {
				paramBox.Refresh()
				return
			}
			pForm := widget.NewForm()
			for _, f := range act.Params {
				field := f
				switch field.Kind {
				case actions.ParamMultiline:
					e := widget.NewMultiLineEntry()
					e.SetMinRowsVisible(3)
					e.SetPlaceHolder(field.Placeholder)
					e.SetText(field.Default)
					fieldGetters[field.Key] = func() string { return e.Text }
					pForm.Append(field.Label, e)
				case actions.ParamSelect:
					sel := widget.NewSelect(field.Options, nil)
					sel.SetSelected(field.Default)
					fieldGetters[field.Key] = func() string { return sel.Selected }
					pForm.Append(field.Label, sel)
				case actions.ParamBool:
					chk := widget.NewCheck("", nil)
					chk.SetChecked(field.Default == "true")
					fieldGetters[field.Key] = func() string {
						if chk.Checked {
							return "true"
						}
						return "false"
					}
					pForm.Append(field.Label, chk)
				default:
					e := widget.NewEntry()
					e.SetPlaceHolder(field.Placeholder)
					e.SetText(field.Default)
					fieldGetters[field.Key] = func() string { return e.Text }
					pForm.Append(field.Label, e)
				}
			}
			paramBox.Add(ui.PanelCard("Action Parameters", act.Description, pForm))
			paramBox.Refresh()
		}

		actSel := widget.NewSelect(actOpts, rebuildParams)
		if len(actOpts) > 0 {
			actSel.SetSelected(actOpts[0])
		}
		typeSel := widget.NewSelect([]string{"interval", "daily", "weekly", "monthly", "once", "cron"}, nil)
		typeSel.SetSelected("interval")

		baseForm := widget.NewForm(
			widget.NewFormItem("Name", nameE),
			widget.NewFormItem("Action", actSel),
			widget.NewFormItem("Schedule Type", typeSel),
			widget.NewFormItem("Expression (30m, 09:00, 0 3 * * *)", exprE),
			widget.NewFormItem("Timezone (IANA)", tzE),
			widget.NewFormItem("Target Group (blank=all)", grpE),
			widget.NewFormItem("Max Runs (0=unlimited)", maxE),
		)
		dlg := dialog.NewCustomConfirm("New Scheduled Task", "Create", "Cancel", container.NewVScroll(container.NewVBox(baseForm, paramBox)), func(ok bool) {
			if !ok || strings.TrimSpace(nameE.Text) == "" {
				return
			}
			mr, _ := strconv.Atoi(strings.TrimSpace(maxE.Text))
			params := map[string]string{}
			for k, fn := range fieldGetters {
				params[k] = strings.TrimSpace(fn())
			}
			actDef := actByLabel[actSel.Selected]
			if err := actions.ValidateParams(actDef.ID, params); err != nil {
				dialog.ShowInformation("Invalid parameters", err.Error(), b.Window)
				return
			}
			rawParams, _ := json.Marshal(params)
			var saved protocol.ScheduledJob
			b.Request("POST", "/schedules", protocol.ScheduledJob{
				Name: strings.TrimSpace(nameE.Text), ActionID: actDef.ID, Params: string(rawParams),
				ScheduleType: typeSel.Selected, ScheduleExpr: strings.TrimSpace(exprE.Text),
				Timezone: strings.TrimSpace(tzE.Text), TargetGroup: strings.TrimSpace(grpE.Text), MaxRuns: mr,
			}, &saved, reload)
		}, b.Window)
		ui.FitDialog(dlg, b.Window, 660, 560)
		dlg.Show()
	}

	selectedID := func() string {
		sel := jobList.Selection.Selected(jobList.SourceKeys())
		if len(sel) != 1 {
			return ""
		}
		return sel[0]
	}

	bar := container.NewHBox(
		ui.Heading("Persistent Task Scheduler"),
		layout.NewSpacer(),
		ui.Primary("New Schedule", theme.ContentAddIcon(), openCreate),
		widget.NewButton("Run Now", func() {
			if id := selectedID(); id != "" {
				b.Request("POST", "/schedules/"+id+"/run-now", nil, nil, reload)
			}
		}),
		widget.NewButton("Pause", func() {
			if id := selectedID(); id != "" {
				b.Request("POST", "/schedules/"+id+"/pause", nil, nil, reload)
			}
		}),
		widget.NewButton("Resume", func() {
			if id := selectedID(); id != "" {
				b.Request("POST", "/schedules/"+id+"/resume", nil, nil, reload)
			}
		}),
		widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			if id := selectedID(); id != "" {
				b.Request("DELETE", "/schedules/"+id, nil, nil, reload)
			}
		}),
		widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), reload),
	)

	split := container.NewVSplit(jobList.Container, container.NewBorder(ui.Heading("Execution History"), nil, nil, nil, runList.Container))
	split.Offset = 0.58
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, split))
}

func (b *Handler) exportPage() fyne.CanvasObject {
	sourceSel := widget.NewSelect([]string{"devices", "audit", "accounts", "roles", "schedules"}, nil)
	sourceSel.SetSelected("devices")
	formatSel := widget.NewSelect([]string{"csv", "json", "jsonl", "xlsx", "txt", "pdf", "zip"}, nil)
	formatSel.SetSelected("csv")
	queryE := widget.NewEntry()
	queryE.SetPlaceHolder("Optional search filter…")
	limitE := widget.NewEntry()
	limitE.SetText("1000")
	status := widget.NewLabel("Select a source and format. Exports run off the UI thread and enforce RBAC + redaction.")
	previewOut := widget.NewMultiLineEntry()
	previewOut.SetMinRowsVisible(10)
	previewOut.SetPlaceHolder("Click Preview to inspect matching rows before exporting…")

	histList := ui.NewRecordList([]string{"Time", "Source", "Format", "Size", "Status"}, "No exports generated in this session")
	var histRows []ui.Record

	buildReq := func(preview bool) protocol.ExportRequest {
		lim, _ := strconv.Atoi(strings.TrimSpace(limitE.Text))
		return protocol.ExportRequest{
			Source: sourceSel.Selected, Format: formatSel.Selected,
			Query: strings.TrimSpace(queryE.Text), Limit: lim, Preview: preview,
		}
	}

	previewBtn := widget.NewButtonWithIcon("Preview", theme.VisibilityIcon(), func() {
		status.SetText("Loading preview…")
		var out struct {
			Headers []string   `json:"headers"`
			Rows    [][]string `json:"rows"`
			Count   int        `json:"count"`
		}
		b.Request("POST", "/export", buildReq(true), &out, func() {
			var sb strings.Builder
			sb.WriteString(strings.Join(out.Headers, " | ") + "\n")
			sb.WriteString(strings.Repeat("-", 72) + "\n")
			for _, r := range out.Rows {
				sb.WriteString(strings.Join(r, " | ") + "\n")
			}
			previewOut.SetText(sb.String())
			status.SetText(fmt.Sprintf("Previewing %d row(s)", out.Count))
		})
	})

	exportBtn := ui.Primary("Export & Save", theme.DownloadIcon(), func() {
		req := buildReq(false)
		save := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
			if err != nil || w == nil {
				return
			}
			status.SetText(fmt.Sprintf("Generating %s export (%s)…", req.Source, strings.ToUpper(req.Format)))
			go func() {
				defer w.Close()
				data, err := b.API.PostRaw("/export", req)
				if err == nil {
					_, err = w.Write(data)
				}
				fyne.Do(func() {
					st := "Completed"
					if err != nil {
						st = "Failed: " + err.Error()
						status.SetText(st)
						dialog.ShowError(err, b.Window)
					} else {
						status.SetText(fmt.Sprintf("Exported %s (%s)", w.URI().Name(), adminfiles.TransferSize(int64(len(data)))))
					}
					histRows = append([]ui.Record{{
						Key:   fmt.Sprint(len(histRows) + 1),
						Cells: []ui.Cell{ui.Value(time.Now().Format("15:04:05")), ui.Value(req.Source), ui.Value(strings.ToUpper(req.Format)), ui.Value(adminfiles.TransferSize(int64(len(data)))), ui.Value(st)},
					}}, histRows...)
					histList.Set(histRows)
				})
			}()
		}, b.Window)
		save.SetFileName(fmt.Sprintf("noduno-%s-%s.%s", req.Source, time.Now().Format("20060102-150405"), req.Format))
		ui.FitDialog(save, b.Window, 960, 680)
		save.Show()
	})

	controls := container.NewVBox(
		ui.Heading("Advanced Multi-Format Export Builder"),
		container.NewBorder(nil, nil, container.NewHBox(widget.NewLabel("Source:"), sourceSel, widget.NewLabel("Format:"), formatSel, widget.NewLabel("Max rows:")), nil, limitE),
		container.NewBorder(nil, nil, nil, container.NewHBox(previewBtn, exportBtn), queryE),
	)
	split := container.NewVSplit(previewOut, container.NewBorder(ui.Heading("Session Export History"), nil, nil, nil, histList.Container))
	split.Offset = 0.62
	return container.NewPadded(container.NewBorder(controls, status, nil, nil, split))
}
