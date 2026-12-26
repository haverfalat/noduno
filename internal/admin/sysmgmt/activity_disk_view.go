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

func (b *Handler) DiskActivityView(w state.DeviceContext) fyne.CanvasObject {
	dateList := ui.NewRecordList([]string{"Date", "Events"}, "No disk activity logs recorded yet")
	loadDates := func() {
		var groups []protocol.ActivityLogGroup
		b.Request("GET", fmt.Sprintf("/devices/%d/activity/disk", w.Device.ID), nil, &groups, func() {
			var rows []ui.Record
			for _, g := range groups {
				d := g.Date
				rows = append(rows, ui.Record{
					Key:      d,
					Cells:    []ui.Cell{ui.Value(d), ui.Value(fmt.Sprint(g.Count))},
					Activate: func() { b.openDiskDrilldown(w, d) },
				})
			}
			dateList.Set(rows)
		})
	}
	bar := container.NewHBox(
		ui.Heading("Disk Activity"),
		layout.NewSpacer(),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadDates),
	)
	loadDates()
	return container.NewPadded(container.NewBorder(container.NewVBox(bar, widget.NewSeparator()), nil, nil, nil, dateList.Container))
}

func (b *Handler) openDiskDrilldown(w state.DeviceContext, date string) {
	list := ui.NewRecordList([]string{"Time (UTC)", "Event", "User", "Path 1", "Path 2"}, "No disk events for "+date)
	var entries []protocol.DiskActivityEntry
	var selected *protocol.DiskActivityEntry

	b.Request("GET", fmt.Sprintf("/devices/%d/activity/disk?date=%s", w.Device.ID, date), nil, &entries, func() {
		var rows []ui.Record
		for _, e := range entries {
			entry := e
			imp := widget.MediumImportance
			switch e.EventType {
			case "created":
				imp = widget.SuccessImportance
			case "deleted":
				imp = widget.DangerImportance
			case "moved", "renamed":
				imp = widget.WarningImportance
			}
			rows = append(rows, ui.Record{
				Key: fmt.Sprint(e.ID),
				Cells: []ui.Cell{
					ui.Value(e.EventTime),
					{Text: e.EventType, Importance: imp},
					ui.Value(e.Username),
					ui.Value(e.Path1),
					ui.Value(e.Path2),
				},
				Activate: func() {
					dialog.ShowInformation("Disk Event: "+entry.EventType,
						fmt.Sprintf("Time: %s\nUser: %s\nPath 1: %s\nPath 2: %s", entry.EventTime, entry.Username, entry.Path1, entry.Path2), w)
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
			b.openActivityTimelineDialog(w, selected.EventTime)
		}
	})
	body := container.NewBorder(container.NewHBox(ui.Heading("Disk Activity: "+date), layout.NewSpacer(), timelineBtn), nil, nil, nil, list.Container)
	win := fyne.CurrentApp().NewWindow(fmt.Sprintf("%s / Disk Activity %s", w.Device.Host, date))
	win.SetContent(container.NewPadded(body))
	win.Resize(fyne.NewSize(960, 580))
	win.Show()
}
