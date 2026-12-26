package sysmgmt

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) AppsActivityView(w state.DeviceContext) fyne.CanvasObject {
	dateList := ui.NewRecordList([]string{"Date", "Entries"}, "No application activity logs recorded yet")
	loadDates := func() {
		var groups []protocol.ActivityLogGroup
		b.Request("GET", fmt.Sprintf("/devices/%d/activity/apps", w.Device.ID), nil, &groups, func() {
			var rows []ui.Record
			for _, g := range groups {
				d := g.Date
				rows = append(rows, ui.Record{
					Key:      d,
					Cells:    []ui.Cell{ui.Value(d), ui.Value(fmt.Sprint(g.Count))},
					Activate: func() { b.openAppsDrilldown(w, d) },
				})
			}
			dateList.Set(rows)
		})
	}
	bar := container.NewHBox(
		ui.Heading("Applications"),
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadDates),
	)
	loadDates()
	return container.NewPadded(container.NewBorder(container.NewVBox(bar, widget.NewSeparator()), nil, nil, nil, dateList.Container))
}

func (b *Handler) openAppsDrilldown(w state.DeviceContext, date string) {
	list := ui.NewRecordList([]string{"Time (UTC)", "Application", "Window Title", "Duration (s)", "User"}, "No records for "+date)
	var entries []protocol.AppActivityEntry
	var selected *protocol.AppActivityEntry

	b.Request("GET", fmt.Sprintf("/devices/%d/activity/apps?date=%s", w.Device.ID, date), nil, &entries, func() {
		var rows []ui.Record
		for _, e := range entries {
			entry := e
			rows = append(rows, ui.Record{
				Key: fmt.Sprint(e.ID),
				Cells: []ui.Cell{
					ui.Value(e.StartedAt),
					ui.Value(e.AppName),
					ui.Value(e.WindowTitle),
					ui.Value(fmt.Sprint(e.DurationSec)),
					ui.Value(e.Username),
				},
				Activate: func() {
					dialog.ShowInformation(entry.AppName, fmt.Sprintf("Title: %s\nTime: %s\nDuration: %ds\nUser: %s",
						entry.WindowTitle, entry.StartedAt, entry.DurationSec, entry.Username), w)
				},
			})
		}
		list.Set(rows)
	})
	list.Changed = func(key string) {
		selected = nil
		for i := range entries {
			if fmt.Sprint(entries[i].ID) == key {
				selected = &entries[i]
				break
			}
		}
	}

	timelineBtn := widget.NewButtonWithIcon("Related Activity", theme.HistoryIcon(), func() {
		if selected != nil {
			b.openActivityTimelineDialog(w, selected.StartedAt)
		}
	})
	body := container.NewBorder(container.NewHBox(ui.Heading("Applications: "+date), layout.NewSpacer(), timelineBtn), nil, nil, nil, list.Container)
	win := fyne.CurrentApp().NewWindow(fmt.Sprintf("%s / Applications %s", w.Device.Host, date))
	win.SetContent(container.NewPadded(body))
	win.Resize(fyne.NewSize(920, 580))
	win.Show()
}
