package main

import (
	"flag"
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

type computerWindow struct {
	fyne.Window
	device                           protocol.Device
	manage                           bool
	tabs                             *scrollNav
	overviewTab, networkTab          *container.TabItem
	storageTab, audioTab             *container.TabItem
	status, lastSeen                 *widget.Label
	remove                           *widget.Button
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
			w.audioScope.close()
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

	// Lazy-load heavy tabs on first visit to prevent opening 8+ WebSockets on window open.
	lazyBuilders := map[*container.TabItem]func() fyne.CanvasObject{}
	addLazy := func(title string, icon fyne.Resource, build func() fyne.CanvasObject) *container.TabItem {
		placeholder := container.NewCenter(widget.NewLabel("Loading " + title + "..."))
		item := container.NewTabItemWithIcon(title, icon, placeholder)
		lazyBuilders[item] = build
		return item
	}

	surveillanceTab := addLazy("Surveillance", theme.VisibilityIcon(), func() fyne.CanvasObject { return b.surveillanceView(w) })

	// Clean power-user sidebar grouping:
	w.tabs.Section("LIVE & MEDIA")
	w.tabs.Append(w.overviewTab)
	w.tabs.Append(surveillanceTab)
	w.tabs.Append(w.screen.item)
	w.tabs.Append(w.camera.item)
	w.tabs.Append(w.audioTab)

	w.tabs.Section("ACCESS")
	w.tabs.Append(w.terminals.item)
	w.tabs.Append(w.files.item)
	w.tabs.Append(addLazy("Clipboard", theme.ContentPasteIcon(), func() fyne.CanvasObject { return b.clipboardView(w) }))
	w.tabs.Append(addLazy("Popups", theme.WarningIcon(), func() fyne.CanvasObject { return b.popupView(w) }))

	w.tabs.Section("SYSTEM")
	w.tabs.Append(addLazy("Processes", theme.ListIcon(), func() fyne.CanvasObject { return b.processesView(w) }))
	w.tabs.Append(addLazy("Services", theme.CheckButtonCheckedIcon(), func() fyne.CanvasObject { return b.servicesView(w) }))
	w.tabs.Append(w.storageTab)
	w.tabs.Append(addLazy(regTitle, theme.DocumentIcon(), func() fyne.CanvasObject { return b.registryView(w) }))
	w.tabs.Append(addLazy("Hardware", theme.InfoIcon(), func() fyne.CanvasObject { return b.hardwareView(w) }))
	w.tabs.Append(addLazy("Tools", theme.GridIcon(), func() fyne.CanvasObject { return b.systemToolsView(w) }))

	w.tabs.Section("NETWORK")
	w.tabs.Append(w.networkTab)
	w.tabs.Append(addLazy("Port Forwarding", theme.MediaPlayIcon(), func() fyne.CanvasObject { return b.portForwardView(w) }))
	w.tabs.Append(addLazy("VPN Routes", theme.NavigateNextIcon(), func() fyne.CanvasObject { return b.vpnRoutesView(w) }))
	w.tabs.Append(addLazy("Diagnostics", theme.SearchIcon(), func() fyne.CanvasObject { return b.diagnosticsView(w) }))

	w.tabs.Section("LOGS & CONFIG")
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
	headerLeft := container.NewHBox(widget.NewIcon(theme.ComputerIcon()), heading(d.Host), widget.NewLabel(d.Group+" / "+platform(d.OS)))
	headerRight := container.NewHBox(quickRestart, popTab, widget.NewSeparator(), container.NewCenter(w.status))
	header := container.NewVBox(
		container.NewBorder(nil, nil, headerLeft, headerRight, nil),
		widget.NewSeparator(),
	)
	w.remove = widget.NewButtonWithIcon("Remove Device", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Remove Device", "Stop accepting reports from "+d.Host+" and delete this record?", func(ok bool) {
			if ok {
				b.request("DELETE", fmt.Sprintf("/devices/%d", d.ID), nil, nil, func() { w.Close(); b.refresh() })
			}
		}, w)
	})
	w.remove.Importance = widget.DangerImportance
	footer := container.NewVBox(
		widget.NewSeparator(),
		container.NewBorder(nil, nil, w.lastSeen, w.remove, nil),
	)
	w.SetContent(container.NewPadded(container.NewBorder(header, footer, nil, nil, w.tabs)))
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
	if manage {
		w.remove.Show()
	} else {
		w.remove.Hide()
	}
	state := connection(d.Online)
	w.status.Importance = state.importance
	w.status.SetText(state.text)
	w.lastSeen.SetText("Last seen " + d.LastSeen + " UTC")
	if old.ID == 0 || old.Machine != d.Machine || !reflect.DeepEqual(old.Report, d.Report) {
		w.setTabBody(w.overviewTab, b.overview(w, d))
		r := d.Report
		if r == nil {
			r = &protocol.Report{}
		}
		w.setTabBody(w.networkTab, networkPage(r.Interfaces))
		w.setTabBody(w.storageTab, storagePage(r.Volumes))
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
	return widget.NewCard(title, "", form)
}

func size(n uint64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.0f MiB", float64(n)/(1<<20))
}

func (b *dashboard) overview(w *computerWindow, d protocol.Device) fyne.CanvasObject {
	r := d.Report
	if r == nil {
		r = &protocol.Report{}
	}

	// Visual status chips
	onlineChip := statusChip(theme.ErrorIcon(), "Offline", color.NRGBA{R: 235, G: 77, B: 75, A: 50})
	if d.Online {
		onlineChip = statusChip(theme.ConfirmIcon(), "Online", color.NRGBA{R: 46, G: 160, B: 67, A: 50})
	}
	verText := d.Version
	if verText == "" {
		verText = "unknown"
	}
	osChip := statusChip(theme.ComputerIcon(), fmt.Sprintf("%s / %s | Agent %s", platform(d.OS), d.Arch, verText), color.NRGBA{R: 70, G: 110, B: 180, A: 45})
	chips := container.NewHBox(onlineChip, osChip)
	if r.SessionHelper != nil {
		if r.SessionHelper.Connected {
			chips.Add(statusChip(theme.AccountIcon(), fmt.Sprintf("Helper: %s (Sess %d)", r.SessionHelper.Username, r.SessionHelper.SessionID), color.NRGBA{R: 46, G: 160, B: 67, A: 45}))
		} else {
			chips.Add(statusChip(theme.WarningIcon(), "Helper Disconnected", color.NRGBA{R: 230, G: 162, B: 60, A: 45}))
		}
	}

	// Power & Quick Control Strip right inside Overview
	powerAction := func(label, op string, pwr string) {
		dialog.ShowConfirm("Confirm "+label, fmt.Sprintf("Execute %s on %s?", label, d.Host), func(ok bool) {
			if !ok {
				return
			}
			go func() {
				req := protocol.SysMgmtFrame{Op: op, PowerAction: pwr}
				_, err := b.sysMgmtCall(d.ID, req)
				if err != nil {
					fyne.Do(func() { dialog.ShowError(err, w) })
				} else if b.notifs != nil {
					fyne.Do(func() { b.notifs.Add("info", label, "Sent "+label+" to "+d.Host) })
				}
			}()
		}, w)
	}

	btnSurv := primary("Surveillance", theme.VisibilityIcon(), func() {
		for idx, it := range w.tabs.Items {
			if it.Text == "Surveillance" {
				w.tabs.SelectIndex(idx)
				return
			}
		}
	})
	btnScreen := widget.NewButtonWithIcon("Remote Desktop", theme.ComputerIcon(), func() { w.screen.start() })
	btnTerm := widget.NewButtonWithIcon("Terminal", theme.DocumentCreateIcon(), func() { w.terminals.start() })
	btnFiles := widget.NewButtonWithIcon("Files", theme.FolderOpenIcon(), func() { w.files.start() })
	btnCam := widget.NewButtonWithIcon("Camera", theme.MediaVideoIcon(), func() { w.camera.start() })
	btnAudio := widget.NewButtonWithIcon("Audio", theme.VolumeUpIcon(), func() { w.tabs.Select(w.audioTab) })
	btnLock := widget.NewButtonWithIcon("Restrictions / Lock", theme.WarningIcon(), func() {
		b.openLockDialog(w, d)
	})
	btnDemo := widget.NewButtonWithIcon("Cast Screen", theme.MediaPlayIcon(), func() {
		b.openDemoCastDialog(w, []protocol.Device{d})
	})
	btnWebsites := widget.NewButtonWithIcon("Websites", theme.SearchIcon(), func() {
		b.showWebsitesFor(w, []protocol.Device{d})
	})

	btnRestartAgent := widget.NewButtonWithIcon("Restart Agent", theme.ViewRefreshIcon(), func() { powerAction("Restart Agent", "agent.restart", "") })
	btnSleep := widget.NewButtonWithIcon("Sleep", theme.MediaPauseIcon(), func() { powerAction("Sleep", "power.action", "sleep") })
	btnReboot := widget.NewButtonWithIcon("Restart OS", theme.MediaReplayIcon(), func() { powerAction("Restart OS", "power.action", "restart") })
	btnShutdown := widget.NewButtonWithIcon("Shut Down", theme.MediaStopIcon(), func() { powerAction("Shut Down", "power.action", "shutdown") })
	btnShutdown.Importance = widget.DangerImportance

	if !d.Online {
		btnSurv.Disable()
		btnScreen.Disable()
		btnTerm.Disable()
		btnFiles.Disable()
		btnCam.Disable()
		btnLock.Disable()
		btnDemo.Disable()
		btnWebsites.Disable()
		btnRestartAgent.Disable()
		btnSleep.Disable()
		btnReboot.Disable()
		btnShutdown.Disable()
	}

	actionCard := widget.NewCard("Quick Actions", "", container.NewVBox(
		container.NewHBox(btnSurv, btnScreen, btnTerm, btnFiles, btnCam, btnAudio),
		container.NewHBox(btnLock, btnDemo, btnWebsites, widget.NewSeparator(), btnRestartAgent, btnSleep, btnReboot, btnShutdown),
	))

	topSection := container.NewVBox(chips)
	if !d.Online {
		offlineMsg := "Device is offline. Showing last known data"
		if d.LastSeen != "" {
			offlineMsg += " from " + d.LastSeen + " UTC"
		}
		offlineMsg += "."
		topSection.Add(statusChip(theme.WarningIcon(), offlineMsg, color.NRGBA{R: 235, G: 77, B: 75, A: 65}))
	}
	topSection.Add(actionCard)

	// Visual Live Resource Gauges
	if r.Metrics != nil {
		m := r.Metrics
		tempSub := fmt.Sprintf("%d active processes", m.ActiveProcs)
		if m.TempC > 0 {
			tempSub = fmt.Sprintf("%.1f C | %s", m.TempC, tempSub)
		}
		memUsed := ""
		if d.Memory > 0 && r.MemoryAvailable > 0 && d.Memory >= r.MemoryAvailable {
			memUsed = fmt.Sprintf("%s / %s", size(d.Memory-r.MemoryAvailable), size(d.Memory))
		} else {
			memUsed = fmt.Sprintf("%.1f%% used", m.MemPct)
		}
		netSub := fmt.Sprintf("RX %s/s | TX %s/s", transferSize(m.NetRxBps), transferSize(m.NetTxBps))
		battText := "AC Power"
		battPct := 100.0
		if m.BatteryPct >= 0 {
			battPct = float64(m.BatteryPct)
			battText = fmt.Sprintf("%d%%", m.BatteryPct)
			if m.BatteryCharging {
				battText += " (AC)"
			}
		}
		gauges := container.NewGridWithColumns(4,
			metricGaugeCard("CPU", theme.ComputerIcon(), m.CPUPct, fmt.Sprintf("%.1f%%", m.CPUPct), tempSub),
			metricGaugeCard("Memory", theme.StorageIcon(), m.MemPct, fmt.Sprintf("%.1f%%", m.MemPct), memUsed),
			metricGaugeCard("Disk", theme.FolderIcon(), m.DiskPct, fmt.Sprintf("%.1f%%", m.DiskPct), fmt.Sprintf("%d volume(s)", len(r.Volumes))),
			metricGaugeCard("Power / Net", theme.InfoIcon(), battPct, battText, netSub),
		)
		topSection.Add(gauges)
	}

	var total, available, boot, cores, swap string
	if d.Memory > 0 {
		total = size(d.Memory)
	}
	if r.MemoryAvailable > 0 {
		available = size(r.MemoryAvailable)
	}
	if r.SwapTotal > 0 {
		swap = size(r.SwapUsed) + " of " + size(r.SwapTotal)
	}
	if r.BootTime > 0 {
		boot = time.Unix(int64(r.BootTime), 0).Format("2006-01-02 15:04 MST")
	}
	if r.Cores > 0 {
		cores = fmt.Sprint(r.Cores)
	}
	system := facts("System", "Platform", platform(d.OS), "Release", r.System, "Kernel", r.Kernel, "Architecture", d.Arch, "Last boot", boot)
	hardware := facts("Hardware", "Model", r.Model, "Processor", r.Processor, "Physical cores", cores, "Logical CPUs", fmt.Sprint(d.CPUs), "Memory", total, "Available", available, "Swap used", swap)
	inventory := facts("Inventory", "Computer", d.Host, "Device account", d.Username, "Group", d.Group, "Agent", d.Version, "Enrollment IP", d.IP, "Device ID", fmt.Sprint(d.ID))
	var ips []string
	for _, a := range r.Interfaces {
		for _, addr := range a.Addresses {
			if !strings.Contains(addr, ":") {
				ips = append(ips, a.Name+"  "+addr)
			}
		}
	}
	local := facts("Local network", "IPv4", strings.Join(ips, "\n"))
	right := container.NewVBox(inventory)
	if r.LockState != nil || r.DemoActive {
		castVal := "Inactive"
		if r.DemoActive {
			mode := r.DemoMode
			if mode == "" {
				mode = "window"
			}
			castVal = "Active (" + mode + ")"
		}
		netVal, scrVal, inpVal, monVal := "Enabled", "Unlocked", "Unlocked", "Normal"
		if ls := r.LockState; ls != nil {
			if ls.InternetDisabled {
				netVal = "Disabled"
			}
			if ls.ScreenLocked {
				scrVal = "Locked"
			}
			if ls.InputLocked {
				inpVal = "Locked"
			}
			if ls.MonitorOff {
				monVal = "Blackout (Off)"
			}
		}
		right.Add(facts("Restrictions & Screen Cast",
			"Screen Cast", castVal,
			"Internet", netVal,
			"Screen Lock", scrVal,
			"Input Lock", inpVal,
			"Monitor", monVal,
		))
	}
	if len(r.Graphics)+len(r.Displays) > 0 {
		right.Add(facts("Graphics", "GPU", strings.Join(r.Graphics, "\n"), "Displays", strings.Join(r.Displays, "\n")))
	}
	if len(ips) > 0 {
		right.Add(local)
	}
	if r.SessionHelper != nil || len(r.UserSessions) > 0 {
		var execCtx, helperStr, desktopStr string
		if r.SessionHelper != nil {
			switch r.SessionHelper.Mode {
			case "session0_service":
				execCtx = "Windows Service (Session 0)"
			case "user_agent":
				execCtx = "User Session Agent"
			case "system_daemon":
				execCtx = "System Daemon (root)"
			default:
				execCtx = "Interactive Session"
			}
			if r.SessionHelper.Connected {
				helperStr = fmt.Sprintf("Connected (Session %d, %s)", r.SessionHelper.SessionID, r.SessionHelper.Username)
			} else if r.SessionHelper.LastError != "" {
				helperStr = "Disconnected (" + r.SessionHelper.LastError + ")"
			} else {
				helperStr = "Waiting for user sign-in"
			}
			if r.SessionHelper.DesktopReady {
				desktopStr = "Ready (Screen / Input / Clipboard)"
			} else {
				desktopStr = "Unavailable (No interactive helper)"
			}
		}
		var sessLines []string
		for _, s := range r.UserSessions {
			label := s.Username
			if s.Domain != "" {
				label = s.Domain + `\` + s.Username
			}
			line := fmt.Sprintf("Session %d: %s (%s)", s.SessionID, label, s.State)
			if s.HelperConnected {
				line += " [Helper Connected]"
			}
			sessLines = append(sessLines, line)
		}
		right.Add(facts("Sessions & Execution Context",
			"Execution Context", execCtx,
			"Session Helper", helperStr,
			"Desktop Access", desktopStr,
			"Logged-In Users", strings.Join(sessLines, "\n"),
		))
	}
	if d.Report == nil {
		right.Add(widget.NewLabel("Waiting for a detailed agent report."))
	}
	return container.NewVBox(topSection, container.NewGridWithColumns(2, container.NewVBox(system, hardware), right))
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

func storagePage(items []protocol.Volume) fyne.CanvasObject {
	if len(items) == 0 {
		return widget.NewLabel("No mounted volumes reported.")
	}
	body := container.NewVBox()
	for _, v := range items {
		details := container.NewVBox(widget.NewLabel(v.Device + ", " + v.Format))
		if v.Total > 0 {
			bar := widget.NewProgressBar()
			bar.SetValue(float64(v.Used) / float64(v.Total))
			details.Add(bar)
			details.Add(widget.NewLabel(size(v.Used) + " used, " + size(v.Free) + " free, " + size(v.Total) + " total"))
		}
		body.Add(widget.NewCard(v.Mount, "", details))
	}
	return body
}
