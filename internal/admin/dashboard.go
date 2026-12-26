package admin

import (
	"flag"
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/remote"
	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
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
	inspector         *deviceInspector
	groups, accounts  *grid
	search            *widget.Entry
	filter            *widget.Select
	stateFilter       *widget.Select
	status            *widget.Label
	fleetSummary      *widget.Label
	details           map[int64]*computerWindow
	filesTab, termTab *workspace
	bulk              *bulkEngine
	syncBulk          func()
	bulkWrap          *fyne.Container
	collabSummary     *widget.Label
	devicesTop        *fyne.Container
	notifs            *notificationCenter
	openPalette       func()
	releases          map[string]protocol.ReleaseInfo
	refreshUpdatesUI  func()
	refreshIAM        func()
	remoteH           *remote.Handler
	bgTasks           *bgTaskManager
}

func isNarrowWindow(w fyne.Window) bool {
	if browserServer() == "" || w == nil || w.Canvas() == nil {
		return false
	}
	sz := w.Canvas().Size()
	return sz.Width > 0 && sz.Width < 760
}

func (b *dashboard) openAppearanceDialog() {
	curDensity, curTheme := loadAppearance(fyne.CurrentApp())
	densitySel := widget.NewRadioGroup([]string{"Ultra", "Compact", "Comfortable"}, func(v string) {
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

	themeSel := widget.NewRadioGroup([]string{"System", "Dark", "Light"}, func(v string) {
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

	content := container.NewVBox(
		widget.NewLabelWithStyle("Theme", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		themeSel,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Density", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		densitySel,
	)
	dlg := dialog.NewCustom("Appearance", "Done", container.NewPadded(content), b.Window)
	fitDialog(dlg, b.Window, 340, 360)
	dlg.Show()
}

func openDashboard(w fyne.Window, c client.Client, admin bool) {
	if w == nil {
		w = fyne.CurrentApp().NewWindow("Noduno")
	} else {
		w.SetTitle("Noduno")
	}
	b := &dashboard{
		Window:       w,
		api:          c,
		admin:        admin,
		done:         make(chan struct{}),
		details:      make(map[int64]*computerWindow),
		status:       ui.MutedLabel("Loading..."),
		fleetSummary: ui.MutedLabel(""),
		bulk:         newBulkEngine(),
		notifs:       newNotificationCenter(),
		bgTasks:      newBgTaskManager(),
	}
	lazyDash := map[*container.TabItem]func() fyne.CanvasObject{}
	addDashLazy := func(title string, icon fyne.Resource, build func() fyne.CanvasObject) *container.TabItem {
		item := container.NewTabItemWithIcon(title, icon, container.NewCenter(widget.NewLabel("Loading "+title+"...")))
		lazyDash[item] = build
		return item
	}

	b.tabs = container.NewAppTabs(
		container.NewTabItemWithIcon("Devices", theme.ComputerIcon(), b.devicePage()),
		container.NewTabItemWithIcon("Groups", theme.FolderIcon(), b.groupPage()),
		addDashLazy("Profiles", theme.SettingsIcon(), b.profilesPage),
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
	var sidebarItems []*ui.NavItem
	if mobile {
		mobileBody = container.NewStack(b.tabs.Selected().Content)
	} else {
		desktopBody = container.NewStack(b.tabs.Selected().Content)
	}
	updateSidebarHighlight := func() {
		sel := b.tabs.SelectedIndex()
		for i, nav := range sidebarItems {
			nav.SetActive(i == sel)
		}
	}
	pageTitle := heading("Devices")
	b.tabs.OnSelected = func(item *container.TabItem) {
		pageTitle.SetText(item.Text)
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

	notifBtn := widget.NewButtonWithIcon("Alerts", theme.WarningIcon(), func() { b.notifs.Show(b.Window) })
	notifBtn.Alignment = widget.ButtonAlignLeading
	notifBtn.Importance = widget.LowImportance
	b.notifs.OnChange = func(unread int) {
		if unread > 0 {
			notifBtn.SetText(fmt.Sprintf("Alerts (%d)", unread))
			notifBtn.Importance = widget.HighImportance
		} else {
			notifBtn.SetText("Alerts")
			notifBtn.Importance = widget.LowImportance
		}
		notifBtn.Refresh()
	}

	paletteBtn := widget.NewButtonWithIcon("", theme.SearchIcon(), func() {
		if b.openPalette != nil {
			b.openPalette()
		}
	})
	paletteBtn.Importance = widget.LowImportance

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
	b.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if ev.Name == fyne.KeyEscape && b.tabs != nil && b.tabs.SelectedIndex() == 0 {
			b.clearDeviceSelection()
		}
	})

	refresh := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), b.refresh)
	refresh.Importance = widget.LowImportance

	footerRow := container.New(layout.NewCustomPaddedLayout(3, 3, 10, 10),
		container.NewBorder(nil, nil, b.fleetSummary, container.NewHBox(b.status, refresh)),
	)
	footer := container.NewVBox(widget.NewSeparator(), footerRow)

	banners := container.NewVBox(b.buildCastBar(), b.bgTasks.View())

	if mobile {
		mobileMenuBtn := widget.NewButtonWithIcon("", theme.MenuIcon(), func() {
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
		topRow := container.NewPadded(container.NewBorder(nil, nil, mobileMenuBtn, container.NewHBox(paletteBtn, notifBtn), pageTitle))
		b.SetContent(container.NewBorder(container.NewVBox(topRow, widget.NewSeparator(), banners), footer, nil, nil, mobileBody))
	} else {
		logoImg := canvas.NewImageFromResource(appIcon)
		logoImg.FillMode = canvas.ImageFillContain
		logoImg.SetMinSize(fyne.NewSize(20, 20))
		brandRow := container.New(layout.NewCustomPaddedLayout(6, 8, 10, 8),
			container.NewHBox(
				container.NewCenter(logoImg),
				widget.NewLabelWithStyle("Noduno", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				layout.NewSpacer(),
				paletteBtn,
			),
		)

		navCol := container.NewVBox()
		for i, it := range b.tabs.Items {
			if i == 3 || i == 5 {
				navCol.Add(widget.NewSeparator())
			}
			idx := i
			nav := ui.NewNavItem(it.Text, it.Icon, func() {
				b.tabs.SelectIndex(idx)
			})
			nav.SetActive(idx == b.tabs.SelectedIndex())
			sidebarItems = append(sidebarItems, nav)
			navCol.Add(nav)
		}

		appearanceBtn := widget.NewButtonWithIcon("Appearance", theme.ColorPaletteIcon(), b.openAppearanceDialog)
		appearanceBtn.Alignment = widget.ButtonAlignLeading
		appearanceBtn.Importance = widget.LowImportance

		shortcutsBtn := widget.NewButtonWithIcon("Shortcuts", theme.HelpIcon(), func() { showShortcutsDialog(b.Window) })
		shortcutsBtn.Alignment = widget.ButtonAlignLeading
		shortcutsBtn.Importance = widget.LowImportance

		changePW := widget.NewButtonWithIcon("Password", theme.SettingsIcon(), b.changeOwnPassword)
		changePW.Alignment = widget.ButtonAlignLeading
		changePW.Importance = widget.LowImportance

		exit := widget.NewButtonWithIcon("Sign out", theme.LogoutIcon(), func() { b.signOut(false) })
		exit.Alignment = widget.ButtonAlignLeading
		exit.Importance = widget.LowImportance

		sideFooter := container.NewVBox(
			widget.NewSeparator(),
			notifBtn,
			appearanceBtn,
			shortcutsBtn,
			changePW,
			exit,
		)

		minW := canvas.NewRectangle(color.Transparent)
		minW.SetMinSize(fyne.NewSize(168, 1))
		sideInner := container.NewBorder(
			container.NewVBox(brandRow, widget.NewSeparator()),
			sideFooter,
			nil,
			nil,
			container.NewVScroll(navCol),
		)
		sidePanel := ui.NewSurface(ui.ColorNameSurface, "", 0, 0, 6, 6, container.NewStack(minW, sideInner))
		sidebar := container.NewHBox(sidePanel, widget.NewSeparator())
		rightContent := container.NewBorder(banners, footer, nil, nil, desktopBody)
		b.SetContent(container.NewBorder(nil, nil, sidebar, nil, rightContent))
	}

	if browserServer() == "" {
		b.Resize(fyne.NewSize(1240, 760))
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
