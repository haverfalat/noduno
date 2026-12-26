package admin

import (
	"flag"
	"fmt"
	"reflect"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

type computerWindow struct {
	fyne.Window
	device                           protocol.Device
	manage                           bool
	tabs                             *scrollNav
	overviewTab, networkTab          *container.TabItem
	storageTab, audioTab             *container.TabItem
	status, lastSeen                 *widget.Label
	files, terminals, screen, camera *workspace
	audioScope                       *viewScope
	audioPanel                       fyne.CanvasObject
	onClose                          []func()
}

func (b *dashboard) deviceDetails(d protocol.Device) {
	b.selectDevice(d.ID)
	b.logUI(d.ID, "device.open", d.Host, map[string]any{"os": d.OS, "online": d.Online})
	if w := b.details[d.ID]; w != nil {
		w.Show()
		w.RequestFocus()
		return
	}
	w := &computerWindow{Window: fyne.CurrentApp().NewWindow(d.Host + ", Noduno"), status: heading(""), lastSeen: widget.NewLabel("")}
	b.details[d.ID] = w
	w.SetOnClosed(func() {
		for _, fn := range w.onClose {
			fn()
		}
		w.files.close()
		w.terminals.close()
		w.screen.close()
		w.camera.close()
		if w.audioScope != nil {
			w.audioScope.Close()
		}
		if b.details[d.ID] == w {
			delete(b.details, d.ID)
		}
	})
	w.tabs = newScrollNav()
	w.tabs.SetCompact(isNarrowWindow(b.Window), w.Window)

	newScrollTab := func(title string, icon fyne.Resource) *container.TabItem {
		return container.NewTabItemWithIcon(title, icon, container.NewVScroll(container.NewVBox()))
	}

	w.terminals = b.newWorkspace(w, "terminal", "Terminal", b.terminalView)
	w.terminals.item.Icon = theme.DocumentCreateIcon()
	w.files = b.newWorkspace(w, "files", "Files", b.filesView)
	w.files.item.Icon = theme.FolderOpenIcon()
	w.screen = b.newWorkspace(w, "screen", "Remote Desktop", b.screenView)
	w.screen.item.Icon = theme.ComputerIcon()
	w.camera = b.newWorkspace(w, "camera", "Camera", b.cameraView)
	w.camera.item.Icon = theme.MediaVideoIcon()

	w.overviewTab = newScrollTab("Overview", theme.HomeIcon())
	w.audioTab = newScrollTab("Audio", theme.VolumeUpIcon())
	w.networkTab = newScrollTab("Interfaces", theme.MailForwardIcon())
	w.storageTab = newScrollTab("Storage", theme.StorageIcon())

	regTitle := "System Config"
	if d.OS == "windows" {
		regTitle = "Registry"
	}

	lazyBuilders := map[*container.TabItem]func() fyne.CanvasObject{}
	addLazy := func(title string, icon fyne.Resource, build func() fyne.CanvasObject) *container.TabItem {
		placeholder := container.NewCenter(widget.NewLabel("Loading " + title + "..."))
		item := container.NewTabItemWithIcon(title, icon, placeholder)
		lazyBuilders[item] = build
		return item
	}

	surveillanceTab := addLazy("Surveillance", theme.VisibilityIcon(), func() fyne.CanvasObject { return b.surveillanceView(w) })

	w.tabs.Section("Live & Media")
	w.tabs.Append(w.overviewTab)
	w.tabs.Append(surveillanceTab)
	w.tabs.Append(w.screen.item)
	w.tabs.Append(w.camera.item)
	w.tabs.Append(w.audioTab)
	w.tabs.Append(addLazy("Media Player", theme.MediaPlayIcon(), func() fyne.CanvasObject { return b.mediaPlayerView(w) }))

	w.tabs.Section("Access")
	w.tabs.Append(w.terminals.item)
	w.tabs.Append(w.files.item)
	w.tabs.Append(addLazy("Clipboard", theme.ContentPasteIcon(), func() fyne.CanvasObject { return b.clipboardView(w) }))
	w.tabs.Append(addLazy("Popups", theme.WarningIcon(), func() fyne.CanvasObject { return b.popupView(w) }))

	w.tabs.Section("System")
	w.tabs.Append(addLazy("Processes", theme.ListIcon(), func() fyne.CanvasObject { return b.processesView(w) }))
	w.tabs.Append(addLazy("Services", theme.CheckButtonCheckedIcon(), func() fyne.CanvasObject { return b.servicesView(w) }))
	w.tabs.Append(w.storageTab)
	w.tabs.Append(addLazy(regTitle, theme.DocumentIcon(), func() fyne.CanvasObject { return b.registryView(w) }))
	w.tabs.Append(addLazy("Hardware", theme.InfoIcon(), func() fyne.CanvasObject { return b.hardwareView(w) }))
	w.tabs.Append(addLazy("Tools", theme.GridIcon(), func() fyne.CanvasObject { return b.systemToolsView(w) }))

	w.tabs.Section("Network")
	w.tabs.Append(w.networkTab)
	w.tabs.Append(addLazy("Port Forwarding", theme.MediaPlayIcon(), func() fyne.CanvasObject { return b.portForwardView(w) }))
	w.tabs.Append(addLazy("VPN Routes", theme.NavigateNextIcon(), func() fyne.CanvasObject { return b.vpnRoutesView(w) }))
	w.tabs.Append(addLazy("Diagnostics", theme.SearchIcon(), func() fyne.CanvasObject { return b.diagnosticsView(w) }))

	w.tabs.Section("Logs & Config")
	w.tabs.Append(addLazy("Applications", theme.ComputerIcon(), func() fyne.CanvasObject { return b.appsActivityView(w) }))
	w.tabs.Append(addLazy("Disk Activity", theme.FolderIcon(), func() fyne.CanvasObject { return b.diskActivityView(w) }))
	w.tabs.Append(addLazy("Screenshots", theme.MediaPhotoIcon(), func() fyne.CanvasObject { return b.screenshotsActivityView(w) }))
	w.tabs.Append(addLazy("Metrics", theme.InfoIcon(), func() fyne.CanvasObject { return b.monitoringView(w) }))
	w.tabs.Append(addLazy("Location", theme.SearchIcon(), func() fyne.CanvasObject { return b.locationView(w) }))
	w.tabs.Append(addLazy("Audit Log", theme.HistoryIcon(), func() fyne.CanvasObject { return b.auditPage(w.Window, d.ID) }))
	w.tabs.Append(addLazy("Agent Settings", theme.SettingsIcon(), func() fyne.CanvasObject { return b.agentConfigView(w) }))

	w.tabs.OnSelected = func(item *container.TabItem) {
		b.logUI(d.ID, "device.tab", item.Text, map[string]any{"tab": item.Text})
		if build, ok := lazyBuilders[item]; ok {
			delete(lazyBuilders, item)
			item.Content = build()
		}
	}

	b.bindCommandPalette(w.Window, func() []paletteAction {
		var acts []paletteAction
		for idx, item := range w.tabs.Items {
			i := idx
			acts = append(acts, paletteAction{
				label: fmt.Sprintf("%s / %s", d.Host, item.Text),
				run:   func() { w.tabs.SelectIndex(i) },
			})
		}
		return acts
	})

	quickRestart := widget.NewButtonWithIcon("Restart Agent", theme.ViewRefreshIcon(), func() {
		dialog.ShowConfirm("Restart Agent", "Restart the Noduno agent worker on "+d.Host+"?", func(ok bool) {
			if !ok {
				return
			}
			go func() { _, _ = b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "agent.restart"}) }()
		}, w)
	})
	popTab := widget.NewButtonWithIcon("Pop Out", theme.ViewFullScreenIcon(), func() {
		cur := w.tabs.Selected()
		if cur == nil {
			return
		}
		pop := fyne.CurrentApp().NewWindow(d.Host + " / " + cur.Text)
		pop.SetContent(cur.Content)
		if isNarrowWindow(b.Window) {
			pop.Resize(b.Window.Canvas().Size())
		} else {
			pop.Resize(fyne.NewSize(1020, 680))
		}
		pop.Show()
	})
	quickRestart.Importance = widget.LowImportance
	popTab.Importance = widget.LowImportance
	headerLeft := container.NewHBox(widget.NewIcon(theme.ComputerIcon()), heading(d.Host), ui.MutedLabel(d.Group+", "+platform(d.OS)))
	headerRight := container.NewHBox(quickRestart, popTab, container.NewCenter(w.status))
	header := container.NewVBox(
		ui.NewSurface(ui.ColorNameSurface, "", 0, 0, 12, 8, container.NewBorder(nil, nil, headerLeft, headerRight, nil)),
		widget.NewSeparator(),
	)
	footer := container.NewVBox(
		widget.NewSeparator(),
		container.New(layout.NewCustomPaddedLayout(4, 4, 12, 12), w.lastSeen),
	)
	w.SetContent(container.NewBorder(header, footer, nil, nil, w.tabs))
	b.updateWindow(w, d)
	if isNarrowWindow(b.Window) {
		w.Resize(b.Window.Canvas().Size())
	} else {
		w.Resize(fyne.NewSize(1160, 700))
	}
	w.CenterOnScreen()
	w.Show()
	if browserServer() == "" && flag.Lookup("test.v") == nil {
		maximizeWindow(w)
	}
}

func (w *computerWindow) setTabBody(item *container.TabItem, body fyne.CanvasObject) {
	if item == nil {
		return
	}
	scroll, ok := item.Content.(*container.Scroll)
	if !ok {
		return
	}
	scroll.Content = container.NewPadded(body)
	scroll.Refresh()
}

func (b *dashboard) updateWindow(w *computerWindow, d protocol.Device) {
	old := w.device
	manage := b.canManageDevice(d)
	audioChanged := old.ID == 0 || old.Online != d.Online || w.manage != manage || !reflect.DeepEqual(old.ReportAudio(), d.ReportAudio())
	w.device = d
	w.manage = manage
	w.files.sync()
	w.terminals.sync()
	w.screen.sync()
	w.camera.sync()
	state := connection(d.Online)
	w.status.Importance = state.Importance
	w.status.SetText(state.Text)
	w.lastSeen.SetText("Last seen " + d.LastSeen + " UTC")
	if old.ID == 0 || old.Machine != d.Machine || !reflect.DeepEqual(old.Report, d.Report) {
		w.setTabBody(w.overviewTab, b.overview(w, d))
		r := d.Report
		if r == nil {
			r = &protocol.Report{}
		}
		w.setTabBody(w.networkTab, networkPage(r.Interfaces))
		w.setTabBody(w.storageTab, b.storagePage(w, r.Volumes))
	}
	if audioChanged {
		w.setTabBody(w.audioTab, b.audioPage(w))
	}
}

func deviceField(name, value string) *widget.FormItem {
	label := widget.NewLabel(value)
	label.Wrapping = fyne.TextWrapBreak
	label.Selectable = true
	return widget.NewFormItem(name, label)
}

func facts(title string, fields ...string) fyne.CanvasObject {
	form := widget.NewForm()
	for i := 0; i < len(fields); i += 2 {
		if fields[i+1] != "" {
			form.AppendItem(deviceField(fields[i], fields[i+1]))
		}
	}
	return ui.PanelCard(title, "", form)
}

func networkPage(items []protocol.Adapter) fyne.CanvasObject {
	if len(items) == 0 {
		return widget.NewLabel("No network interfaces reported.")
	}
	body := container.NewVBox()
	for _, active := range []bool{true, false} {
		for _, a := range items {
			if (len(a.Addresses) > 0) != active {
				continue
			}
			body.Add(facts(a.Name, "Hardware port", a.Port, "IP addresses", strings.Join(a.Addresses, "\n"), "MAC address", a.Hardware, "MTU", fmt.Sprint(a.MTU), "Flags", a.Flags))
		}
	}
	return body
}

func (b *dashboard) storagePage(w *computerWindow, items []protocol.Volume) fyne.CanvasObject {
	if len(items) == 0 {
		return ui.MutedLabel("No mounted volumes reported.")
	}
	var totalAll, usedAll, freeAll uint64
	for _, v := range items {
		totalAll += v.Total
		usedAll += v.Used
		freeAll += v.Free
	}
	canFiles := b.available(w.device, "files")

	body := container.NewVBox()
	if totalAll > 0 {
		totalPct := float64(usedAll) / float64(totalAll) * 100
		sumStats := container.NewGridWithColumns(4,
			widget.NewLabel(fmt.Sprintf("%d volumes", len(items))),
			widget.NewLabel("Used: "+size(usedAll)),
			widget.NewLabel("Free: "+size(freeAll)),
			widget.NewLabel(fmt.Sprintf("Total: %s (%.0f%%)", size(totalAll), totalPct)),
		)
		body.Add(ui.PanelCard("Storage Summary", "", container.NewVBox(
			sumStats,
			ui.VisualBar(totalPct, ui.MeterColor(totalPct)),
		)))
	}

	grid := container.NewGridWithColumns(2)
	for _, vol := range items {
		v := vol
		var pct float64
		if v.Total > 0 {
			pct = float64(v.Used) / float64(v.Total) * 100
		}
		meta := v.Device
		if v.Format != "" {
			if meta != "" {
				meta += ", "
			}
			meta += v.Format
		}
		browseBtn := widget.NewButtonWithIcon("Browse Files", theme.FolderOpenIcon(), func() {
			b.openFilesAt(w, v.Mount)
		})
		if !canFiles || v.Mount == "" {
			browseBtn.Disable()
		}
		topRow := container.NewBorder(nil, nil, nil, browseBtn, ui.MutedLabel(meta))
		details := container.NewVBox(topRow)
		if v.Total > 0 {
			details.Add(ui.VisualBar(pct, ui.MeterColor(pct)))
			statsRow := container.NewGridWithColumns(3,
				widget.NewLabel("Used: "+size(v.Used)),
				widget.NewLabel("Free: "+size(v.Free)),
				widget.NewLabel(fmt.Sprintf("Total: %s (%.0f%%)", size(v.Total), pct)),
			)
			details.Add(statsRow)
		}
		grid.Add(ui.PanelCard(v.Mount, "", details))
	}
	body.Add(grid)
	return body
}
