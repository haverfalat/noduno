package main

import (
	"flag"
	"fmt"
	"image/color"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

type dashboard struct {
	selectedDevice int64
	fyne.Window
	api               client.Client
	admin             bool
	done              chan struct{}
	busy, pending     bool
	data              protocol.Inventory
	tabs              *container.AppTabs
	devices           *deviceList
	grid              *deviceGrid
	groups, accounts  *grid
	search            *widget.Entry
	filter            *widget.Select
	stateFilter       *widget.Select
	status            *widget.Label
	details           map[int64]*computerWindow
	filesTab, termTab *workspace
	bulk              *bulkEngine
	syncBulk          func()
	collabSummary     *widget.Label
	devicesTop        *fyne.Container
	notifs            *notificationCenter
	openPalette       func()
	releases          map[string]protocol.ReleaseInfo
	refreshUpdatesUI  func()
	refreshIAM        func()
	activeCast        *screenCastSession
	activeBroadcast   *audioBroadcastSession
	broadcastBar      *fyne.Container
	broadcastLabel    *widget.Label
	broadcastVU       *widget.ProgressBar
}

func isNarrowWindow(w fyne.Window) bool {
	if browserServer() == "" || w == nil || w.Canvas() == nil {
		return false
	}
	sz := w.Canvas().Size()
	return sz.Width > 0 && sz.Width < 760
}

func fitDialog(dlg dialog.Dialog, parent fyne.Window, w, h float32) {
	if parent != nil && parent.Canvas() != nil {
		sz := parent.Canvas().Size()
		if sz.Width > 80 && w > sz.Width-24 {
			w = sz.Width - 24
		}
		if sz.Height > 100 && h > sz.Height-64 {
			h = sz.Height - 64
		}
	}
	dlg.Resize(fyne.NewSize(w, h))
}

func openDashboard(w fyne.Window, c client.Client, admin bool) {
	if w == nil {
		w = fyne.CurrentApp().NewWindow("Noduno")
	} else {
		w.SetTitle("Noduno")
	}
	b := &dashboard{Window: w, api: c, admin: admin,
		done: make(chan struct{}), details: make(map[int64]*computerWindow), status: widget.NewLabel("Loading..."),
		bulk: newBulkEngine(), notifs: newNotificationCenter()}
	lazyDash := map[*container.TabItem]func() fyne.CanvasObject{}
	addDashLazy := func(title string, icon fyne.Resource, build func() fyne.CanvasObject) *container.TabItem {
		item := container.NewTabItemWithIcon(title, icon, container.NewCenter(widget.NewLabel("Loading "+title+"...")))
		lazyDash[item] = build
		return item
	}

	b.tabs = container.NewAppTabs(
		container.NewTabItemWithIcon("Devices", theme.ComputerIcon(), b.devicePage()),
		container.NewTabItemWithIcon("Groups", theme.FolderIcon(), b.groupPage()),
		container.NewTabItemWithIcon("Bulk Jobs", theme.ListIcon(), b.bulkJobsPage()),
		addDashLazy("Schedules", theme.HistoryIcon(), b.schedulerPage),
		addDashLazy("Exports", theme.DownloadIcon(), b.exportPage),
		addDashLazy("Updates", theme.UploadIcon(), b.updatesPage),
		addDashLazy("Audit Log", theme.DocumentIcon(), func() fyne.CanvasObject { return b.auditPage(b.Window, 0) }),
	)
	if browserServer() != "" && w.Canvas().Size().Width < 760 {
		b.tabs.SetTabLocation(container.TabLocationBottom)
	} else {
		b.tabs.SetTabLocation(container.TabLocationLeading)
	}

	if admin {
		b.tabs.Append(addDashLazy("Access Control", theme.AccountIcon(), b.iamPage))
	}
	b.openPalette = b.bindCommandPalette(b.Window, nil)

	mobile := isNarrowWindow(b.Window)
	var mobileBody *fyne.Container
	var desktopBody *fyne.Container
	var sidebarBtns []*widget.Button
	if mobile {
		mobileBody = container.NewStack(b.tabs.Selected().Content)
	} else {
		desktopBody = container.NewStack(b.tabs.Selected().Content)
	}
	updateSidebarHighlight := func() {
		sel := b.tabs.SelectedIndex()
		for i, btn := range sidebarBtns {
			if i == sel {
				btn.Importance = widget.HighImportance
			} else {
				btn.Importance = widget.LowImportance
			}
			btn.Refresh()
		}
	}
	breadcrumb := heading("Noduno / Devices")
	b.tabs.OnSelected = func(item *container.TabItem) {
		breadcrumb.SetText("Noduno / " + item.Text)
		b.logUI(0, "tab.select", item.Text, map[string]any{"tab": item.Text})
		if build, ok := lazyDash[item]; ok {
			delete(lazyDash, item)
			item.Content = build()
			b.tabs.Refresh()
		}
		if mobileBody != nil {
			mobileBody.Objects = []fyne.CanvasObject{item.Content}
			mobileBody.Refresh()
		}
		if desktopBody != nil {
			desktopBody.Objects = []fyne.CanvasObject{item.Content}
			desktopBody.Refresh()
			updateSidebarHighlight()
		}
		if b.grid != nil && item.Text == "Devices" && b.grid.active.Load() {
			b.grid.wake()
		}
	}

	curDensity, curTheme := loadAppearance(fyne.CurrentApp())
	densitySel := widget.NewSelect([]string{"Ultra", "Compact", "Comfortable"}, func(v string) {
		d := densityCompact
		switch v {
		case "Ultra":
			d = densityUltra
		case "Comfortable":
			d = densityComfortable
		}
		curDensity = d
		applyAppearance(fyne.CurrentApp(), curDensity, curTheme)
	})
	switch curDensity {
	case densityUltra:
		densitySel.SetSelected("Ultra")
	case densityComfortable:
		densitySel.SetSelected("Comfortable")
	default:
		densitySel.SetSelected("Compact")
	}

	themeSel := widget.NewSelect([]string{"System", "Dark", "Light"}, func(v string) {
		m := themeSystem
		switch v {
		case "Dark":
			m = themeDark
		case "Light":
			m = themeLight
		}
		curTheme = m
		applyAppearance(fyne.CurrentApp(), curDensity, curTheme)
	})
	switch curTheme {
	case themeDark:
		themeSel.SetSelected("Dark")
	case themeLight:
		themeSel.SetSelected("Light")
	default:
		themeSel.SetSelected("System")
	}

	notifBtn := widget.NewButtonWithIcon("Alerts", theme.WarningIcon(), func() { b.notifs.Show(b.Window) })
	notifBtn.Importance = widget.LowImportance
	b.notifs.onChange = func(unread int) {
		if unread > 0 {
			notifBtn.SetText(fmt.Sprintf("Alerts (%d)", unread))
			notifBtn.Importance = widget.HighImportance
		} else {
			notifBtn.SetText("Alerts")
			notifBtn.Importance = widget.LowImportance
		}
		notifBtn.Refresh()
	}

	paletteBtn := widget.NewButtonWithIcon("Cmd+K", theme.SearchIcon(), func() {
		if b.openPalette != nil {
			b.openPalette()
		}
	})
	paletteBtn.Importance = widget.LowImportance
	helpBtn := widget.NewButtonWithIcon("Shortcuts", theme.HelpIcon(), func() { showShortcutsDialog(b.Window) })
	helpBtn.Importance = widget.LowImportance

	var mobileMenuBtn *widget.Button
	if mobile {
		mobileMenuBtn = widget.NewButtonWithIcon("", theme.MenuIcon(), func() {
			list := container.NewVBox()
			var dlg dialog.Dialog
			for i, it := range b.tabs.Items {
				idx := i
				item := it
				btn := widget.NewButtonWithIcon(item.Text, item.Icon, func() {
					b.tabs.SelectIndex(idx)
					if dlg != nil {
						dlg.Hide()
					}
				})
				btn.Alignment = widget.ButtonAlignLeading
				if idx == b.tabs.SelectedIndex() {
					btn.Importance = widget.HighImportance
				} else {
					btn.Importance = widget.LowImportance
				}
				list.Add(btn)
			}
			dlg = dialog.NewCustom("Navigation", "Close", container.NewVScroll(list), b.Window)
			fitDialog(dlg, b.Window, 400, 520)
			dlg.Show()
		})
		mobileMenuBtn.Importance = widget.HighImportance
	}

	var topRow fyne.CanvasObject
	if mobile {
		topRow = container.NewBorder(nil, nil, mobileMenuBtn, container.NewHBox(paletteBtn, notifBtn), breadcrumb)
	} else {
		rightTools := container.NewHBox(paletteBtn, densitySel, themeSel, notifBtn, helpBtn)
		topRow = container.NewBorder(nil, nil, breadcrumb, rightTools, nil)
	}
	topBar := container.NewVBox(
		topRow,
		b.buildCastBar(),
		b.buildBroadcastBar(),
		widget.NewSeparator(),
	)

	// Global keyboard shortcuts: Cmd/Ctrl+/ focuses search, Cmd/Ctrl+R refreshes.
	focusSearch := func(fyne.Shortcut) {
		if b.search != nil {
			b.tabs.SelectIndex(0)
			b.Canvas().Focus(b.search)
		}
	}
	b.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeySlash, Modifier: fyne.KeyModifierSuper}, focusSearch)
	b.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeySlash, Modifier: fyne.KeyModifierControl}, focusSearch)
	b.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierSuper}, func(fyne.Shortcut) { b.refresh() })
	b.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { b.refresh() })

	refresh := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), b.refresh)
	changePW := widget.NewButtonWithIcon("Password", theme.SettingsIcon(), b.changeOwnPassword)
	exit := widget.NewButtonWithIcon("Sign out", theme.LogoutIcon(), func() { b.signOut(false) })
	refresh.Importance, changePW.Importance, exit.Importance = widget.LowImportance, widget.LowImportance, widget.LowImportance
	var footerRow fyne.CanvasObject = container.NewBorder(nil, nil, b.status, container.NewHBox(refresh, changePW, exit), nil)
	if mobile {
		footerRow = container.NewHScroll(container.NewHBox(b.status, refresh, changePW, exit))
	}
	footer := container.NewVBox(widget.NewSeparator(), footerRow)
	var mainCenter fyne.CanvasObject = b.tabs
	if mobileBody != nil {
		mainCenter = mobileBody
	} else if desktopBody != nil {
		sideCol := container.NewVBox()
		sectionBreaks := map[int]string{
			0: "FLEET",
			3: "AUTOMATION",
			5: "SYSTEM",
		}
		for i, it := range b.tabs.Items {
			if sec, ok := sectionBreaks[i]; ok {
				if i > 0 {
					sideCol.Add(widget.NewSeparator())
				}
				sideCol.Add(widget.NewLabelWithStyle(sec, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
			}
			idx := i
			btn := widget.NewButtonWithIcon(it.Text, it.Icon, func() {
				b.tabs.SelectIndex(idx)
			})
			btn.Alignment = widget.ButtonAlignLeading
			if idx == b.tabs.SelectedIndex() {
				btn.Importance = widget.HighImportance
			} else {
				btn.Importance = widget.LowImportance
			}
			sidebarBtns = append(sidebarBtns, btn)
			sideCol.Add(btn)
		}
		minW := canvas.NewRectangle(color.Transparent)
		minW.SetMinSize(fyne.NewSize(176, 1))
		sidebar := container.NewHBox(
			container.NewPadded(container.NewStack(minW, container.NewVScroll(sideCol))),
			widget.NewSeparator(),
		)
		mainCenter = container.NewBorder(nil, nil, sidebar, nil, container.NewPadded(desktopBody))
	}
	b.SetContent(container.NewPadded(container.NewBorder(topBar, footer, nil, nil, mainCenter)))
	if browserServer() == "" {
		b.Resize(fyne.NewSize(1240, 740))
	}
	b.CenterOnScreen()
	b.SetOnClosed(b.stop)
	b.Show()
	if browserServer() == "" && flag.Lookup("test.v") == nil {
		maximizeWindow(b.Window)
	}
	b.loadReleases(nil)
	b.refresh()
	go b.watchInventory()
	go b.checkAdminUpdateOnLogin()
}

func (b *dashboard) watchInventory() {
	var version uint64
	for {
		select {
		case <-b.done:
			return
		default:
		}
		var next uint64
		err := b.api.Do("GET", "/inventory/changes?since="+strconv.FormatUint(version, 10), nil, &next)
		if err != nil {
			if err == client.Unauthorized {
				fyne.Do(b.refresh)
				return
			}
			select {
			case <-b.done:
				return
			case <-time.After(time.Second):
			}
		} else {
			version = next
		}
		// A timeout also updates offline states and last contact times.
		fyne.Do(b.refresh)
	}
}

func (b *dashboard) stop() {
	select {
	case <-b.done:
		return
	default:
		close(b.done)
	}

	if b.activeBroadcast != nil {
		b.activeBroadcast.stop()
		b.activeBroadcast = nil
	}
	if b.filesTab != nil {
		b.filesTab.close()
	}
	if b.termTab != nil {
		b.termTab.close()
	}
	for _, w := range b.details {
		w.Close()
	}
	go b.api.Do("POST", "/logout", nil, nil)
}

func (b *dashboard) signOut(expired bool) {
	b.stop()
	w := b.Window
	if browserServer() == "" {
		w = fyne.CurrentApp().NewWindow("Noduno")
		w.Resize(fyne.NewSize(410, 340))
		w.CenterOnScreen()
		login(w)
		w.Show()
		b.Close()
	} else {
		w.SetOnClosed(nil)
		login(w)
	}
	if expired {
		dialog.ShowInformation("Session expired", "Sign in again to continue.", w)
	}
}

func (b *dashboard) logUI(deviceID int64, action, detail string, meta map[string]any) {
	if b == nil || b.api.Token == "" || flag.Lookup("test.v") != nil {
		return
	}
	go func() {
		_ = b.api.Do("POST", "/audit/ui", map[string]any{
			"device_id": deviceID,
			"action":    action,
			"detail":    detail,
			"metadata":  meta,
		}, nil)
	}()
}

func (b *dashboard) request(method, path string, in, out any, success func()) {
	go func() {
		err := b.api.Do(method, path, in, out)
		fyne.Do(func() {
			select {
			case <-b.done:
				return
			default:
			}
			if path == "/inventory" {
				b.busy = false
				if b.pending {
					b.pending = false
					defer b.refresh()
				}
			}
			if err == client.Unauthorized {
				b.signOut(true)
				return
			}
			if err != nil {
				if b.notifs != nil {
					b.notifs.Add("error", method+" "+path+" failed", err.Error())
				}
				if path == "/inventory" {
					b.status.SetText("Refresh failed: " + err.Error())
				} else {
					dialog.ShowError(err, b)
				}
				return
			}
			success()
		})
	}()
}

func (b *dashboard) refresh() {
	select {
	case <-b.done:
		return
	default:
	}
	if b.busy {
		b.pending = true
		return
	}
	b.busy = true
	var data protocol.Inventory
	b.request("GET", "/inventory", nil, &data, func() {
		b.data = data
		b.updateGroups()
		b.updateDevices()
		if b.refreshUpdatesUI != nil {
			b.refreshUpdatesUI()
		}
		b.selectDevice(b.selectedDevice)
		if b.admin {
			b.updateAccounts()
			if b.refreshIAM != nil {
				b.refreshIAM()
			}
		}
		online := 0
		live := make(map[int64]bool)
		for _, d := range data.Devices {
			if d.Online {
				online++
			}
			live[d.ID] = true
			if w := b.details[d.ID]; w != nil {
				b.updateWindow(w, d)
			}
		}
		for id, w := range b.details {
			if !live[id] {
				w.Close()
			}
		}
		b.status.SetText(fmt.Sprintf("%d online / %d devices, Updated %s", online, len(data.Devices), time.Now().Format("15:04:05")))
	})
}
