package main

import (
	"noduno/internal/protocol"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const allGroups = "All groups"

func platform(os string) string {
	switch os {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	}
	return os
}

func connection(online bool) cell {
	if online {
		return cell{text: "Online", importance: widget.SuccessImportance}
	}
	return cell{text: "Offline", importance: widget.DangerImportance}
}

func (b *dashboard) devicePage() fyne.CanvasObject {
	if b.bulk == nil {
		b.bulk = newBulkEngine()
	}
	list := b.computerList()
	b.grid = b.newDeviceGrid()
	b.search = newSearch("Search computers, systems or accounts", func(string) { b.updateDevices() })
	b.filter = widget.NewSelect([]string{allGroups}, func(sel string) {
		if sel != "" && fyne.CurrentApp() != nil {
			fyne.CurrentApp().Preferences().SetString("noduno.devices.group", sel)
		}
		b.updateDevices()
		if b.syncBulk != nil {
			b.syncBulk()
		}
	})
	savedGroup := allGroups
	if fyne.CurrentApp() != nil {
		if g := fyne.CurrentApp().Preferences().StringWithFallback("noduno.devices.group", allGroups); g != "" {
			savedGroup = g
		}
	}
	if savedGroup != allGroups {
		b.filter.SetOptions([]string{allGroups, savedGroup})
	}
	b.filter.SetSelected(savedGroup)
	selAll := widget.NewButton("Select all", func() {
		if b.devices.recordList.selection.keys == nil {
			b.devices.recordList.selection.keys = map[string]bool{}
		}
		for _, k := range b.devices.recordList.sourceKeys() {
			b.devices.recordList.selection.keys[k] = true
		}
		b.devices.recordList.list.Refresh()
		b.syncGridSelectionBorders()
		if b.syncBulk != nil {
			b.syncBulk()
		}
	})
	invertSel := widget.NewButton("Invert", func() {
		if b.devices.recordList.selection.keys == nil {
			b.devices.recordList.selection.keys = map[string]bool{}
		}
		for _, k := range b.devices.recordList.sourceKeys() {
			if b.devices.recordList.selection.keys[k] {
				delete(b.devices.recordList.selection.keys, k)
			} else {
				b.devices.recordList.selection.keys[k] = true
			}
		}
		b.devices.recordList.list.Refresh()
		b.syncGridSelectionBorders()
		if b.syncBulk != nil {
			b.syncBulk()
		}
	})

	savedWidth := float64(320)
	if fyne.CurrentApp() != nil {
		if v := fyne.CurrentApp().Preferences().FloatWithFallback("noduno.devices.grid_width", 320); v >= 200 && v <= 640 {
			savedWidth = v
		}
	}
	updateGridWidth := func(val float64) {
		w := int32(val)
		sw := int32(720)
		if w >= 420 {
			sw = 960
		} else if w < 270 {
			sw = 480
		}
		b.grid.cardWidth.Store(w)
		b.grid.snapWidth.Store(sw)
		if fyne.CurrentApp() != nil {
			fyne.CurrentApp().Preferences().SetFloat("noduno.devices.grid_width", val)
		}
		if b.devices != nil {
			b.syncDeviceGrid(b.devices.rows)
		}
	}
	gridSizeSlider := widget.NewSlider(200, 640)
	gridSizeSlider.Step = 10
	gridSizeSlider.SetValue(savedWidth)
	updateGridWidth(savedWidth)
	gridSizeSlider.OnChanged = updateGridWidth
	gridSizeBox := container.NewGridWrap(fyne.NewSize(130, 32), gridSizeSlider)

	gridRateSel := widget.NewSelect([]string{"Live 1s", "Live 2s", "Live 5s", "Paused"}, func(val string) {
		switch val {
		case "Live 1s":
			b.grid.intervalMs.Store(1000)
		case "Live 5s":
			b.grid.intervalMs.Store(5000)
		case "Paused":
			b.grid.intervalMs.Store(0)
		default:
			b.grid.intervalMs.Store(2000)
		}
		if fyne.CurrentApp() != nil {
			fyne.CurrentApp().Preferences().SetString("noduno.devices.grid_rate", val)
		}
		b.grid.wake()
	})
	savedRate := "Live 2s"
	if fyne.CurrentApp() != nil {
		savedRate = fyne.CurrentApp().Preferences().StringWithFallback("noduno.devices.grid_rate", "Live 2s")
	}
	gridRateSel.SetSelected(savedRate)

	gridControls := container.NewHBox(widget.NewLabel("Size:"), gridSizeBox, gridRateSel)
	gridControls.Hide()
	b.grid.scroll.Hide()
	bodyStack := container.NewStack(list, b.grid.scroll)

	var listBtn, gridBtn *widget.Button
	setViewMode := func(mode string) {
		isGrid := mode == "grid"
		b.grid.active.Store(isGrid)
		if fyne.CurrentApp() != nil {
			fyne.CurrentApp().Preferences().SetString("noduno.devices.view", mode)
		}
		if isGrid {
			list.Hide()
			b.grid.scroll.Show()
			gridControls.Show()
			gridBtn.Importance = widget.HighImportance
			listBtn.Importance = widget.MediumImportance
			b.syncDeviceGrid(b.devices.rows)
			b.startGridPoller()
			b.grid.wake()
		} else {
			b.grid.scroll.Hide()
			gridControls.Hide()
			list.Show()
			listBtn.Importance = widget.HighImportance
			gridBtn.Importance = widget.MediumImportance
			b.grid.closeStreams()
		}
		listBtn.Refresh()
		gridBtn.Refresh()
	}
	listBtn = widget.NewButtonWithIcon("List", theme.ListIcon(), func() { setViewMode("list") })
	gridBtn = widget.NewButtonWithIcon("Grid", theme.GridIcon(), func() { setViewMode("grid") })

	savedView := "list"
	if fyne.CurrentApp() != nil {
		savedView = fyne.CurrentApp().Preferences().StringWithFallback("noduno.devices.view", "list")
	}
	setViewMode(savedView)

	bulkBar, syncBulk := b.buildBulkToolbar()
	b.syncBulk = syncBulk
	b.collabSummary = widget.NewLabel("Fleet state: loading…")
	b.collabSummary.TextStyle = fyne.TextStyle{Bold: true}
	var bar fyne.CanvasObject
	var collabRow fyne.CanvasObject
	if isNarrowWindow(b.Window) {
		b.collabSummary.Wrapping = fyne.TextWrapWord
		row1 := container.NewGridWithColumns(3, listBtn, gridBtn, b.filter)
		row2 := container.NewGridWithColumns(2, selAll, invertSel)
		bar = container.NewVBox(b.search, row1, row2, gridControls)
		collabRow = b.collabSummary
	} else {
		rightControls := container.NewHBox(listBtn, gridBtn, gridControls, selAll, invertSel, b.filter)
		if browserServer() != "" {
			bar = container.NewVBox(b.search, container.NewHScroll(rightControls))
		} else {
			bar = container.NewBorder(nil, nil, nil, rightControls, b.search)
		}
		collabRow = container.NewHScroll(container.NewHBox(b.collabSummary, layout.NewSpacer()))
	}
	top := container.NewVBox(bar, container.NewHScroll(bulkBar), collabRow)
	return container.NewPadded(container.NewBorder(top, nil, nil, nil, bodyStack))
}

func (b *dashboard) updateDevices() {
	query := b.search.Text
	var rows []protocol.Device
	for _, d := range b.data.Devices {
		if b.filter.Selected != allGroups && b.filter.Selected != d.Group {
			continue
		}
		if !matches(query, d.Host, d.Username, d.OS, b.devicePlatform(d), d.Group, d.IP) {
			continue
		}
		rows = append(rows, d)
	}
	b.setDevices(rows)
}

func (b *dashboard) canManage(group string) bool {
	for _, g := range b.data.Groups {
		if g.Name == group {
			return g.Manage
		}
	}
	return false
}

func (b *dashboard) canManageDevice(d protocol.Device) bool {
	if d.Manage {
		return true
	}
	return b.canManage(d.Group)
}
