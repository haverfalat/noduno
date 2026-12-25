package bulk

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
)

func (b *Handler) openBulkJobMonitor(job *Job) {
	win := fyne.CurrentApp().NewWindow(fmt.Sprintf("Bulk Job #%s, %s, Noduno", job.ID, job.Action.Name))
	bar := widget.NewProgressBar()
	summary := widget.NewLabel("")
	search := ui.NewSearch("Filter target results", nil)
	list := ui.NewRecordList([]string{"Device", "OS", "State", "Attempts", "Duration", "Result"}, "No targets")
	search.OnChanged = func(q string) { list.Filter(q) }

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
		var rows []ui.Record
		for _, r := range job.Results {
			res := r
			stCell := ui.Value(res.State.Label())
			switch res.State {
			case stateSucceeded:
				stCell.Importance = widget.SuccessImportance
			case stateFailed, stateTimedOut, stateCancelled:
				stCell.Importance = widget.DangerImportance
			case stateRunning:
				stCell.Importance = widget.WarningImportance
			}
			dur := ""
			if res.Duration > 0 {
				dur = res.Duration.Round(10 * 1e6).String()
			}
			rows = append(rows, ui.Record{
				Key: strconv.FormatInt(res.Device.ID, 10),
				Cells: []ui.Cell{
					ui.Value(res.Device.Host),
					ui.Value(platform(res.Device.OS)),
					stCell,
					ui.Value(strconv.Itoa(res.Attempts)),
					ui.Value(dur),
					ui.Value(res.Message),
				},
				Activate: func() {
					detailLabel.SetText(fmt.Sprintf("Device: %s (%s)\nState: %s\nMessage: %s\n\nOutput:\n%s",
						res.Device.Host, platform(res.Device.OS), res.State, res.Message, res.Output))
				},
			})
		}
		job.mu.Unlock()
		list.Set(rows)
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
	retryBtn := widget.NewButtonWithIcon("Retry Failed", theme.ViewRefreshIcon(), func() { b.Engine.RetryFailed(b, job) })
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
		container.NewHBox(ui.Heading(job.Action.Name), layout.NewSpacer(), retryBtn, cancelBtn, exportBtn),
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

func (b *Handler) JobsPage() fyne.CanvasObject {
	list := ui.NewRecordList([]string{"Job ID", "Action", "Category", "Started", "Status", "Targets"}, "No bulk jobs have been run in this session")
	refresh := func() {
		b.Engine.mu.Lock()
		jobs := append([]*Job(nil), b.Engine.jobs...)
		b.Engine.mu.Unlock()
		var rows []ui.Record
		for _, j := range jobs {
			job := j
			c := job.counts()
			rows = append(rows, ui.Record{
				Key: job.ID,
				Cells: []ui.Cell{
					ui.Value(job.ID),
					ui.Value(job.Action.Name),
					ui.Value(job.Action.Category),
					ui.Value(job.Started.Format("15:04:05")),
					ui.Value(job.overallStatus()),
					ui.Value(fmt.Sprintf("%d ok / %d err / %d total", c.Succeeded, c.Failed, c.Total)),
				},
				Activate: func() { b.openBulkJobMonitor(job) },
			})
		}
		list.Set(rows)
	}
	b.Engine.mu.Lock()
	b.Engine.onChange = func() { fyne.Do(refresh) }
	b.Engine.mu.Unlock()
	top := container.NewHBox(ui.Heading("Bulk Execution History"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), refresh))
	refresh()
	return container.NewPadded(container.NewBorder(top, nil, nil, nil, list.Container))
}
