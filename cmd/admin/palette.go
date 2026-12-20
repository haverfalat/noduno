package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

type paletteAction struct {
	label string
	run   func()
}

func (b *dashboard) bindCommandPalette(win fyne.Window, extra func() []paletteAction) func() {
	open := func() {
		var all []paletteAction
		for _, d := range b.data.Devices {
			dev := d
			state := "Offline"
			if dev.Online {
				state = "Online"
			}
			all = append(all, paletteAction{
				label: fmt.Sprintf("Device, %s (%s, %s, %s)", dev.Host, dev.Group, platform(dev.OS), state),
				run:   func() { b.deviceDetails(dev) },
			})
		}
		if extra != nil {
			all = append(all, extra()...)
		}
		// Bulk actions (applies to selected devices, or all online devices if none selected).
		targets := b.selectedDevices()
		if len(targets) == 0 {
			for _, d := range b.data.Devices {
				if d.Online {
					targets = append(targets, d)
				}
			}
		}
		if len(targets) > 0 {
			for _, act := range bulkRegistry() {
				a := act
				t := targets
				all = append(all, paletteAction{
					label: fmt.Sprintf("Bulk [%s], %s (%d target%s)", a.Category, a.Name, len(t), map[bool]string{true: "s", false: ""}[len(t) != 1]),
					run:   func() { b.openBulkActionDialog(a, t) },
				})
			}
		}
		all = append(all,
			paletteAction{label: "Websites", run: func() { b.showWebsites(win) }},
			paletteAction{label: "Tab, Devices", run: func() { b.tabs.SelectIndex(0) }},
			paletteAction{label: "Tab, Groups", run: func() { b.tabs.SelectIndex(1) }},
			paletteAction{label: "Tab, Files", run: func() { b.tabs.Select(b.filesTab.item) }},
			paletteAction{label: "Tab, Terminal", run: func() { b.tabs.Select(b.termTab.item) }},
			paletteAction{label: "Action, Refresh Inventory", run: b.refresh},
			paletteAction{label: "Appearance, Density: Ultra-Compact", run: func() { _, m := loadAppearance(fyne.CurrentApp()); applyAppearance(fyne.CurrentApp(), densityUltra, m) }},
			paletteAction{label: "Appearance, Density: Compact", run: func() {
				_, m := loadAppearance(fyne.CurrentApp())
				applyAppearance(fyne.CurrentApp(), densityCompact, m)
			}},
			paletteAction{label: "Appearance, Density: Comfortable", run: func() {
				_, m := loadAppearance(fyne.CurrentApp())
				applyAppearance(fyne.CurrentApp(), densityComfortable, m)
			}},
			paletteAction{label: "Appearance, Theme: Dark", run: func() { d, _ := loadAppearance(fyne.CurrentApp()); applyAppearance(fyne.CurrentApp(), d, themeDark) }},
			paletteAction{label: "Appearance, Theme: Light", run: func() { d, _ := loadAppearance(fyne.CurrentApp()); applyAppearance(fyne.CurrentApp(), d, themeLight) }},
			paletteAction{label: "Help, Keyboard Shortcuts", run: func() { showShortcutsDialog(win) }},
		)

		filtered := append([]paletteAction{}, all...)
		var dlg dialog.Dialog
		query := widget.NewEntry()
		query.SetPlaceHolder("Type to search devices, modules, or actions…")

		list := widget.NewList(
			func() int { return len(filtered) },
			func() fyne.CanvasObject { return widget.NewLabel("") },
			func(i widget.ListItemID, o fyne.CanvasObject) {
				if i < len(filtered) {
					o.(*widget.Label).SetText(filtered[i].label)
				}
			},
		)
		list.OnSelected = func(id widget.ListItemID) {
			if id >= 0 && id < len(filtered) {
				act := filtered[id].run
				if dlg != nil {
					dlg.Hide()
				}
				act()
			}
		}
		query.OnChanged = func(q string) {
			q = strings.ToLower(strings.TrimSpace(q))
			filtered = filtered[:0]
			for _, a := range all {
				if q == "" || strings.Contains(strings.ToLower(a.label), q) {
					filtered = append(filtered, a)
				}
			}
			list.Refresh()
		}
		query.OnSubmitted = func(string) {
			if len(filtered) > 0 {
				act := filtered[0].run
				if dlg != nil {
					dlg.Hide()
				}
				act()
			}
		}

		body := container.NewBorder(query, nil, nil, nil, list)
		dlg = dialog.NewCustom("Command Palette (Cmd/Ctrl+K)", "Close", body, win)
		fitDialog(dlg, win, 560, 380)
		dlg.Show()
		win.Canvas().Focus(query)
	}

	win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierSuper}, func(fyne.Shortcut) { open() })
	win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { open() })
	return open
}
