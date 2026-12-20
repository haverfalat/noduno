package main

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func (b *dashboard) groupPage() fyne.CanvasObject {
	b.groups = newGrid([]string{"Group", "Your access", "Online / total", "", "", ""}, []float32{270, 160, 160, 120, 120, 125}, "No groups available")
	bar := container.NewHBox(
		widget.NewButtonWithIcon("Device Restrictions…", theme.WarningIcon(), func() {
			b.openBatchLockDialog(b.Window, nil)
		}),
		widget.NewButtonWithIcon("Cast Screen…", theme.MediaPlayIcon(), func() {
			b.openDemoCastDialog(b.Window, nil)
		}),
		layout.NewSpacer(),
	)
	if b.admin {
		bar.Add(primary("New group", theme.FolderNewIcon(), b.group))
	}
	return container.NewPadded(container.NewBorder(bar, nil, nil, nil, b.groups.Container))
}

func (b *dashboard) updateGroups() {
	type count struct{ online, total int }
	counts := map[string]count{}
	for _, d := range b.data.Devices {
		n := counts[d.Group]
		n.total++
		if d.Online {
			n.online++
		}
		counts[d.Group] = n
	}
	names := []string{allGroups}
	var rows [][]cell
	for _, g := range b.data.Groups {
		names = append(names, g.Name)
		n := counts[g.Name]
		role := "Viewer"
		var enroll, installer cell
		if g.Manage {
			role = "Operator"
			installer = action("Installer", func() { b.installer(g.Name) })
			enroll = action("Enroll device", func() { b.invite(g.Name) })
		}
		if b.admin {
			role = "Administrator"
		}
		view := action("View devices", func() {
			b.search.SetText("")
			b.filter.SetSelected(g.Name)
			b.tabs.SelectIndex(0)
		})
		rows = append(rows, []cell{value(g.Name), value(role), value(fmt.Sprintf("%d / %d", n.online, n.total)), view, enroll, installer})
	}
	b.groups.set(rows)
	b.filter.SetOptions(names)
	if !slices.Contains(names, b.filter.Selected) {
		saved := allGroups
		if fyne.CurrentApp() != nil {
			saved = fyne.CurrentApp().Preferences().StringWithFallback("noduno.devices.group", allGroups)
		}
		if slices.Contains(names, saved) {
			b.filter.SetSelected(saved)
		} else {
			b.filter.SetSelected(allGroups)
		}
	}
}

func (b *dashboard) accountPage() fyne.CanvasObject {
	b.accounts = newGrid([]string{"Username", "Account type", "Group access", ""}, []float32{210, 165, 395, 145}, "No accounts available")
	bar := container.NewHBox(layout.NewSpacer(), primary("New account", theme.ContentAddIcon(), b.user))
	return container.NewPadded(container.NewBorder(bar, nil, nil, nil, b.accounts.Container))
}

func (b *dashboard) updateAccounts() {
	if b.accounts == nil {
		return
	}
	roles := map[string][]string{}
	for _, g := range b.data.Grants {
		roles[g.Username] = append(roles[g.Username], g.Group+", "+g.Role)
	}
	var rows [][]cell
	for _, a := range b.data.Accounts {
		if a.Admin {
			rows = append(rows, []cell{value(a.Username), value("Administrator"), value("All groups"), {}})
			continue
		}
		summary := strings.Join(roles[a.Username], ", ")
		if summary == "" {
			summary = "No access"
		}
		rows = append(rows, []cell{value(a.Username), value("Member"), value(summary), action("Edit access", func() { b.access(a.Username) })})
	}
	b.accounts.set(rows)
}
