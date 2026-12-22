package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/configuration"
	"noduno/internal/events"
	"noduno/internal/protocol"
)

func (b *dashboard) sysMgmtCall(deviceID int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error) {
	stream, err := b.api.OpenSession(deviceID, "sysmgmt")
	if err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	defer stream.Close()
	req.ID = protocol.NewID()
	_ = stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := stream.WriteJSON(req); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	_ = stream.SetReadDeadline(time.Now().Add(20 * time.Second))
	var resp protocol.SysMgmtFrame
	if err := stream.ReadJSON(&resp); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	if resp.Error != "" {
		return resp, fmt.Errorf("%s", resp.Error)
	}
	return resp, nil
}

func (b *dashboard) processesView(w *computerWindow) fyne.CanvasObject {
	list := newRecordList([]string{"PID", "PPID", "Name", "User", "CPU %", "Memory", "Disk R/W", "Flags", "Command"}, "Click Refresh to load processes")
	status := widget.NewLabel("Ready")
	search := newSearch("Filter processes by name, user, PID or command", func(q string) { list.filter(q) })

	var procs []protocol.ProcessDetail
	load := func() {
		if !b.available(w.device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Loading processes…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "proc.list"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				procs = resp.Processes
				var rows []record
				for _, p := range procs {
					flag := ""
					if p.Critical {
						flag = "SYSTEM"
					}
					rows = append(rows, record{
						key: strconv.Itoa(int(p.PID)),
						cells: []cell{
							value(strconv.Itoa(int(p.PID))),
							value(strconv.Itoa(int(p.PPID))),
							value(p.Name),
							value(p.User),
							{text: fmt.Sprintf("%.1f%%", p.CPU), sortValue: fmt.Sprintf("%08.2f", p.CPU)},
							{text: fmt.Sprintf("%s (%.1f%%)", transferSize(int64(p.MemBytes)), p.MemPct), sortValue: fmt.Sprintf("%020d", p.MemBytes)},
							value(transferSize(int64(p.DiskRead)) + " / " + transferSize(int64(p.DiskWrite))),
							value(flag),
							value(p.Command),
						},
					})
				}
				list.set(rows)
				status.SetText(fmt.Sprintf("%d processes, Updated %s", len(procs), time.Now().Format("15:04:05")))
			})
		}()
	}

	killSelected := func(force bool) {
		sel := list.selection.selected(list.sourceKeys())
		if len(sel) == 0 {
			return
		}
		mode := "gracefully terminate"
		if force {
			mode = "FORCE KILL"
		}
		warn := ""
		for _, k := range sel {
			for _, p := range procs {
				if strconv.Itoa(int(p.PID)) == k && p.Critical {
					warn = "\nWARNING: Selection includes a critical system process!"
				}
			}
		}
		dialog.ShowConfirm("Process action", fmt.Sprintf("%s %d selected process(es)?%s", mode, len(sel), warn), func(ok bool) {
			if !ok {
				return
			}
			go func() {
				for _, k := range sel {
					if pid, err := strconv.Atoi(k); err == nil {
						_, _ = b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "proc.kill", PID: int32(pid), Force: force})
					}
				}
				fyne.Do(load)
			}()
		}, w)
	}

	refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load)
	termBtn := widget.NewButton("Terminate", func() { killSelected(false) })
	killBtn := widget.NewButtonWithIcon("Force Kill", theme.DeleteIcon(), func() { killSelected(true) })
	killBtn.Importance = widget.DangerImportance

	bar := container.NewBorder(nil, nil, nil, container.NewHBox(refreshBtn, termBtn, killBtn), search)
	load()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}

func (b *dashboard) servicesView(w *computerWindow) fyne.CanvasObject {
	list := newRecordList([]string{"Service", "Display Name", "Status", "Startup", "Description"}, "Click Refresh to load services")
	status := widget.NewLabel("Ready")
	search := newSearch("Filter services", func(q string) { list.filter(q) })
	onlyFailed := false

	var svcs []protocol.ServiceInfo
	render := func() {
		var rows []record
		for _, s := range svcs {
			if onlyFailed && s.Status != "failed" {
				continue
			}
			stCell := value(s.Status)
			if s.Status == "running" {
				stCell.importance = widget.SuccessImportance
			} else if s.Status == "failed" {
				stCell.importance = widget.DangerImportance
			}
			rows = append(rows, record{
				key:   s.Name,
				cells: []cell{value(s.Name), value(s.DisplayName), stCell, value(s.Startup), value(s.Description)},
			})
		}
		list.set(rows)
	}

	load := func() {
		if !b.available(w.device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Loading services…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "svc.list"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				svcs = resp.Services
				render()
				status.SetText(fmt.Sprintf("%d services, Updated %s", len(svcs), time.Now().Format("15:04:05")))
			})
		}()
	}

	svcAction := func(op string) {
		sel := list.selection.selected(list.sourceKeys())
		if len(sel) != 1 {
			dialog.ShowInformation("Select service", "Select one service first.", w)
			return
		}
		name := sel[0]
		status.SetText("Running " + op + " on " + name + "…")
		go func() {
			_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: op, Service: name})
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
					status.SetText("Error: " + err.Error())
					return
				}
				load()
			})
		}()
	}

	failedCheck := widget.NewCheck("Failed only", func(v bool) { onlyFailed = v; render() })
	actions := container.NewHBox(
		failedCheck,
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load),
		widget.NewButton("Start", func() { svcAction("svc.start") }),
		widget.NewButton("Stop", func() { svcAction("svc.stop") }),
		widget.NewButton("Restart", func() { svcAction("svc.restart") }),
	)
	bar := container.NewBorder(nil, nil, nil, actions, search)
	load()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}

func (b *dashboard) registryView(w *computerWindow) fyne.CanvasObject {
	isWin := w.device.OS == "windows"
	pathEntry := widget.NewEntry()
	if isWin {
		pathEntry.SetPlaceHolder(`HKEY_LOCAL_MACHINE\SOFTWARE`)
	} else {
		pathEntry.SetPlaceHolder("sysctl (platform configuration)")
		pathEntry.SetText("sysctl")
	}
	status := widget.NewLabel("Ready")
	subList := newRecordList([]string{"Subkeys / Sections"}, "No subkeys")
	valList := newRecordList([]string{"Name", "Type", "Data"}, "No values")

	var load func(string)
	load = func(p string) {
		if !b.available(w.device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Reading " + p + "…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "reg.list", Path: p})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				if resp.Registry == nil {
					return
				}
				pathEntry.SetText(resp.Registry.Path)
				var sRows []record
				for _, sk := range resp.Registry.Subkeys {
					next := sk
					if resp.Registry.Path != "" {
						sep := "/"
						if isWin {
							sep = `\`
						}
						next = resp.Registry.Path + sep + sk
					}
					target := next
					sRows = append(sRows, record{key: target, cells: []cell{value(sk)}, activate: func() { load(target) }})
				}
				subList.set(sRows)

				var vRows []record
				for _, v := range resp.Registry.Values {
					vRows = append(vRows, record{key: v.Name, cells: []cell{value(v.Name), value(v.Type), value(v.Data)}})
				}
				valList.set(vRows)
				status.SetText(fmt.Sprintf("%d subkeys, %d values", len(sRows), len(vRows)))
			})
		}()
	}

	pathEntry.OnSubmitted = func(p string) { load(p) }
	setBtn := widget.NewButton("Set Value", func() {
		nameE, dataE := widget.NewEntry(), widget.NewEntry()
		typeSel := widget.NewSelect([]string{"REG_SZ", "REG_DWORD", "REG_QWORD", "REG_BINARY", "REG_MULTI_SZ"}, nil)
		typeSel.SetSelected("REG_SZ")
		dialog.ShowForm("Set Value", "Save", "Cancel", []*widget.FormItem{
			widget.NewFormItem("Name", nameE),
			widget.NewFormItem("Type", typeSel),
			widget.NewFormItem("Data", dataE),
		}, func(ok bool) {
			if !ok || nameE.Text == "" {
				return
			}
			go func() {
				_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{
					Op: "reg.set", Path: pathEntry.Text, Name: nameE.Text, ValueType: typeSel.Selected, ValueData: dataE.Text,
				})
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, w)
					} else {
						load(pathEntry.Text)
					}
				})
			}()
		}, w)
	})
	exportBtn := widget.NewButton("Export", func() {
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "reg.export", Path: pathEntry.Text})
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				fyne.CurrentApp().Clipboard().SetContent(resp.ExportText)
				status.SetText("Exported section copied to clipboard")
			})
		}()
	})

	top := container.NewBorder(nil, nil, nil, container.NewHBox(widget.NewButton("Go", func() { load(pathEntry.Text) }), setBtn, exportBtn), pathEntry)
	split := container.NewHSplit(subList.Container, valList.Container)
	split.Offset = 0.28
	load(pathEntry.Text)
	return container.NewPadded(container.NewBorder(top, status, nil, nil, split))
}

func (b *dashboard) hardwareView(w *computerWindow) fyne.CanvasObject {
	body := container.NewVBox(widget.NewLabel("Loading hardware inventory…"))
	status := widget.NewLabel("Ready")

	var load func()
	load = func() {
		if !b.available(w.device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Discovering hardware…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "hw.list"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				hw := resp.Hardware
				if hw == nil {
					return
				}
				body.Objects = nil
				if hw.Battery != nil && hw.Battery.Present {
					state := "Discharging"
					if hw.Battery.Charging {
						state = "Charging"
					}
					body.Add(facts("Battery", "Charge", fmt.Sprintf("%d%% (%s)", hw.Battery.Percent, state), "Health", hw.Battery.Health))
				}
				if len(hw.Sensors) > 0 {
					var pairs []string
					for _, s := range hw.Sensors {
						pairs = append(pairs, s.Name, fmt.Sprintf("%.1f °C", s.TempC))
					}
					body.Add(facts("Temperature Sensors", pairs...))
				}
				var claims []protocol.PeripheralClaim
				_ = b.api.Do("GET", fmt.Sprintf("/devices/%d/peripherals/claims", w.device.ID), nil, &claims)
				claimByID := map[string]protocol.PeripheralClaim{}
				for _, cl := range claims {
					claimByID[cl.PeripheralID] = cl
				}

				makeClaimControls := func(periphID, periphName, kind, mount string) fyne.CanvasObject {
					if cl, taken := claimByID[periphID]; taken {
						lbl := widget.NewLabel("Claimed by " + cl.ClaimedBy)
						lbl.Importance = widget.WarningImportance
						relBtn := widget.NewButton("Release", func() {
							b.request("DELETE", fmt.Sprintf("/devices/%d/peripherals/claims/%d", w.device.ID, cl.ID), nil, nil, load)
						})
						row := container.NewHBox(lbl)
						if mount != "" {
							row.Add(widget.NewButton("Open "+mount, func() {
								b.openFiles(w)
							}))
						}
						row.Add(relBtn)
						return row
					}
					return widget.NewButton("Claim (Passthrough)", func() {
						b.request("POST", fmt.Sprintf("/devices/%d/peripherals/claim", w.device.ID), protocol.PeripheralClaim{
							PeripheralID:   periphID,
							PeripheralName: periphName,
							Kind:           kind,
							Direction:      "remote_to_local",
							MountPoint:     mount,
						}, nil, func() {
							status.SetText("Claimed " + periphName + " exclusively")
							load()
						})
					})
				}

				if len(hw.Optical) > 0 {
					optBox := container.NewVBox()
					for _, drv := range hw.Optical {
						id := drv.ID
						mp := drv.MountPoint
						if mp == "" {
							mp = drv.ID
						}
						optBox.Add(container.NewHBox(
							widget.NewLabel(fmt.Sprintf("%s [%s], Media: %s", drv.Name, mp, drv.MediaStatus)),
							layout.NewSpacer(),
							makeClaimControls("optical:"+drv.ID, drv.Name, "optical", mp),
							widget.NewButton("Eject", func() {
								go func() {
									_, _ = b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "hw.eject", DriveID: id})
									fyne.Do(load)
								}()
							}),
							widget.NewButton("Close tray", func() {
								go func() {
									_, _ = b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "hw.close_tray", DriveID: id})
									fyne.Do(load)
								}()
							}),
						))
					}
					body.Add(widget.NewCard("Optical Drives", "", optBox))
				} else {
					body.Add(widget.NewCard("Optical Drives", "", widget.NewLabel("No optical drives detected.")))
				}
				usbBox := container.NewVBox()
				if len(hw.USB) == 0 {
					usbBox.Add(widget.NewLabel("No USB peripherals reported."))
				} else {
					for _, u := range hw.USB {
						label := u.Name
						if u.MountPoint != "" {
							label += " [" + u.MountPoint + "]"
						}
						if u.SizeBytes > 0 {
							label += " (" + size(u.SizeBytes) + ")"
						}
						if u.DeviceType != "" && u.DeviceType != "other" {
							label += " [" + strings.ToUpper(u.DeviceType) + "]"
						}
						if u.Vendor != "" {
							label += ", " + u.Vendor
						}
						kind := u.DeviceType
						if kind == "" {
							kind = "storage"
						}
						usbBox.Add(container.NewBorder(nil, nil, nil, makeClaimControls(u.ID, u.Name, kind, u.MountPoint), widget.NewLabel(label)))
					}
				}
				body.Add(widget.NewCard(fmt.Sprintf("USB Peripherals & Exclusive Passthrough (%d)", len(hw.USB)), "Exclusive claims prevent multiple admins from colliding on the same drive or peripheral.", usbBox))
				body.Refresh()
				status.SetText("Updated " + time.Now().Format("15:04:05"))
			})
		}()
	}

	top := container.NewHBox(heading("Hardware & Peripherals"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load))
	load()
	return container.NewPadded(container.NewBorder(top, status, nil, nil, container.NewVScroll(body)))
}

func (b *dashboard) monitoringView(w *computerWindow) fyne.CanvasObject {
	cpuBar, memBar, diskBar := widget.NewProgressBar(), widget.NewProgressBar(), widget.NewProgressBar()
	summary := widget.NewLabel("Loading metrics…")
	connList := newRecordList([]string{"Time (UTC)", "Event", "Duration", "Version", "IP"}, "No connection events recorded")
	histList := newRecordList([]string{"Time (UTC)", "CPU %", "RAM %", "Disk %", "Net Rx", "Net Tx", "Battery", "Temp"}, "No metric samples yet")

	updateLive := func() {
		if w.device.Report != nil && w.device.Report.Metrics != nil {
			m := w.device.Report.Metrics
			cpuBar.SetValue(min(1, m.CPUPct/100))
			memBar.SetValue(min(1, m.MemPct/100))
			diskBar.SetValue(min(1, m.DiskPct/100))
			batt := "N/A"
			if m.BatteryPct >= 0 {
				batt = fmt.Sprintf("%d%%", m.BatteryPct)
			}
			summary.SetText(fmt.Sprintf("CPU %.1f%%, RAM %.1f%%, Disk %.1f%%, Net %s/s ↓ %s/s ↑, Procs %d, Battery %s, Uptime %dh",
				m.CPUPct, m.MemPct, m.DiskPct, transferSize(m.NetRxBps), transferSize(m.NetTxBps), m.ActiveProcs, batt, m.UptimeSec/3600))
		}
	}

	load := func() {
		updateLive()
		var hist protocol.DeviceHistory
		b.request("GET", fmt.Sprintf("/devices/%d/history", w.device.ID), nil, &hist, func() {
			var cRows []record
			for _, e := range hist.Connections {
				dur := ""
				if e.DurationS > 0 {
					dur = fmt.Sprintf("%ds", e.DurationS)
				}
				cRows = append(cRows, record{
					key:   fmt.Sprint(e.ID),
					cells: []cell{value(e.At), value(e.Event), value(dur), value(e.Version), value(e.IP)},
				})
			}
			connList.set(cRows)
			var mRows []record
			for i, pt := range hist.Metrics {
				batt := "Unavailable"
				if pt.BatteryPct >= 0 {
					batt = fmt.Sprintf("%d%%", pt.BatteryPct)
				}
				temp := "Unavailable"
				if pt.TempC > 0 {
					temp = fmt.Sprintf("%.1f°C", pt.TempC)
				}
				mRows = append(mRows, record{
					key: fmt.Sprint(i),
					cells: []cell{
						value(pt.At),
						value(fmt.Sprintf("%.1f%%", pt.CPUPct)),
						value(fmt.Sprintf("%.1f%%", pt.MemPct)),
						value(fmt.Sprintf("%.1f%%", pt.DiskPct)),
						value(transferSize(pt.NetRxBps) + "/s"),
						value(transferSize(pt.NetTxBps) + "/s"),
						value(batt),
						value(temp),
					},
				})
			}
			histList.set(mRows)
		})
	}

	gauges := container.NewVBox(
		container.NewHBox(heading("Real-Time Resource Monitoring"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load)),
		summary,
		container.NewGridWithColumns(3,
			widget.NewCard("CPU", "", cpuBar),
			widget.NewCard("Memory", "", memBar),
			widget.NewCard("Storage", "", diskBar),
		),
	)
	split := container.NewVSplit(histList.Container, connList.Container)
	split.Offset = 0.55
	load()
	// Auto-refresh live monitoring every 5 seconds only while Monitoring tab is active.
	stopMon := make(chan struct{})
	w.onClose = append(w.onClose, func() { close(stopMon) })
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stopMon:
				return
			case <-tick.C:
				fyne.Do(func() {
					if sel := w.tabs.Selected(); sel != nil && sel.Text == "Monitoring" {
						load()
					}
				})
			}
		}
	}()
	return container.NewPadded(container.NewBorder(gauges, nil, nil, nil, split))
}

func (b *dashboard) auditPage(parent fyne.Window, deviceID int64) fyne.CanvasObject {
	if parent == nil {
		parent = b.Window
	}
	list := newRecordList([]string{"ID", "Time (UTC)", "Severity", "Category", "User", "Device", "Action", "Result", "Duration", "Trace ID"}, "No audit events found")
	status := widget.NewLabel("Ready")

	offset := 0
	var lastEvents []protocol.AuditEvent
	var load func()

	// Primary smart query entry (supports plain text, "phrases", -negation, and user:/device:/action:/cat:/sev:/err:/meta:/trace:/min_ms:/after:/before:).
	search := newSearch("Search all fields, metadata, hashes (or user:admin sev:ERROR -heartbeat meta:usb)", func(string) {
		offset = 0
		load()
	})

	catSel := widget.NewSelect(append([]string{"All categories"}, events.Categories()...), nil)
	catSel.SetSelected("All categories")
	sevSel := widget.NewSelect(append([]string{"All severities"}, events.Severities()...), nil)
	sevSel.SetSelected("All severities")
	resSel := widget.NewSelect([]string{"All results", "ok", "error", "denied", "failed", "timeout"}, nil)
	resSel.SetSelected("All results")

	timeRangeSel := widget.NewSelect([]string{"Any time", "Last 15m", "Last 1h", "Last 24h", "Last 7d", "Last 30d", "Custom"}, nil)
	timeRangeSel.SetSelected("Any time")

	errorsOnlyCheck := widget.NewCheck("Errors only", nil)

	userEntry := widget.NewEntry()
	userEntry.SetPlaceHolder("e.g. admin,alice")
	deviceEntry := widget.NewEntry()
	if deviceID > 0 {
		deviceEntry.SetText(strconv.FormatInt(deviceID, 10))
	} else {
		deviceEntry.SetPlaceHolder("ID, name, hostname, or IP")
	}
	actionEntry := widget.NewEntry()
	actionEntry.SetPlaceHolder("e.g. screen,usb,terminal")
	errEntry := widget.NewEntry()
	errEntry.SetPlaceHolder("Error message contains...")
	metaEntry := widget.NewEntry()
	metaEntry.SetPlaceHolder("Metadata JSON contains...")
	traceEntry := widget.NewEntry()
	traceEntry.SetPlaceHolder("Trace, Request, or Session ID")
	hashEntry := widget.NewEntry()
	hashEntry.SetPlaceHolder("SHA-256 record/prev hash")
	fromEntry := widget.NewEntry()
	fromEntry.SetPlaceHolder("YYYY-MM-DD HH:MM:SS (UTC)")
	toEntry := widget.NewEntry()
	toEntry.SetPlaceHolder("YYYY-MM-DD HH:MM:SS (UTC)")
	minMsEntry := widget.NewEntry()
	minMsEntry.SetPlaceHolder("Min ms (e.g. 500)")
	maxMsEntry := widget.NewEntry()
	maxMsEntry.SetPlaceHolder("Max ms")

	limitSel := widget.NewSelect([]string{"100", "300", "1000", "2500", "5000"}, nil)
	limitSel.SetSelected("300")
	sortSel := widget.NewSelect([]string{"Newest first", "Oldest first", "Slowest first", "Fastest first"}, nil)
	sortSel.SetSelected("Newest first")

	for _, e := range []*widget.Entry{userEntry, deviceEntry, actionEntry, errEntry, metaEntry, traceEntry, hashEntry, fromEntry, toEntry, minMsEntry, maxMsEntry} {
		e.OnSubmitted = func(string) {
			offset = 0
			load()
		}
	}

	suppressTimeSync := false
	timeRangeSel.OnChanged = func(val string) {
		if suppressTimeSync {
			return
		}
		now := time.Now().UTC()
		switch val {
		case "Any time":
			fromEntry.SetText("")
			toEntry.SetText("")
		case "Last 15m":
			fromEntry.SetText(now.Add(-15 * time.Minute).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 1h":
			fromEntry.SetText(now.Add(-1 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 24h":
			fromEntry.SetText(now.Add(-24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 7d":
			fromEntry.SetText(now.Add(-7 * 24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 30d":
			fromEntry.SetText(now.Add(-30 * 24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Custom":
			return
		}
		offset = 0
		load()
	}

	inspectEvent := func(e protocol.AuditEvent) {
		localTime := "Unavailable"
		if t, err := time.Parse("2006-01-02 15:04:05", e.At); err == nil {
			localTime = t.UTC().Local().Format("2006-01-02 15:04:05 MST")
		}
		var prettyMeta bytes.Buffer
		metaStr := e.Metadata
		if metaStr == "" {
			metaStr = "{}"
		}
		if json.Indent(&prettyMeta, []byte(metaStr), "", "  ") == nil {
			metaStr = prettyMeta.String()
		}
		rawJSON, _ := json.MarshalIndent(e, "", "  ")
		errField := e.Error
		if errField == "" {
			errField = "(none)"
		}
		detail := widget.NewMultiLineEntry()
		detail.SetMinRowsVisible(14)
		detail.SetText(fmt.Sprintf(
			"Event ID:        %d\nTimestamp (UTC): %s\nTimestamp (Loc): %s\nCategory:        %s\nSeverity:        %s\nInitiator:       %s\nTarget Device:   %d\nAction:          %s\nResult:          %s\nError:           %s\nDuration (ms):   %d\nRequest ID:      %s\nTrace ID:        %s\nSession ID:      %s\nSHA-256 Hash:    %s\n\nMetadata (complete):\n%s\n\nRaw Event Record (JSON):\n%s",
			e.ID, e.At, localTime, e.Category, e.Severity, e.Username, e.Device, e.Action, e.Result, errField,
			e.DurationMs, e.RequestID, e.TraceID, e.Session, e.RecordHash, metaStr, string(rawJSON),
		))
		copyJSON := widget.NewButtonWithIcon("Copy Full Event JSON", theme.ContentCopyIcon(), func() {
			fyne.CurrentApp().Clipboard().SetContent(string(rawJSON))
		})
		body := container.NewBorder(container.NewHBox(heading(fmt.Sprintf("Audit Event #%d, %s", e.ID, e.Action)), layout.NewSpacer(), copyJSON), nil, nil, nil, detail)
		// Open inside the exact originating window (never stealing focus to main window).
		dlg := dialog.NewCustom(fmt.Sprintf("Audit Event #%d", e.ID), "Close", body, parent)
		fitDialog(dlg, parent, 740, 520)
		dlg.Show()
	}

	buildQuery := func() string {
		v := url.Values{}
		lim := limitSel.Selected
		if lim == "" {
			lim = "300"
		}
		v.Set("limit", lim)
		if offset > 0 {
			v.Set("offset", strconv.Itoa(offset))
		}
		if q := strings.TrimSpace(search.Text); q != "" {
			v.Set("q", q)
		}
		if dev := strings.TrimSpace(deviceEntry.Text); dev != "" {
			v.Set("device", dev)
		} else if deviceID > 0 {
			v.Set("device", strconv.FormatInt(deviceID, 10))
		}
		if u := strings.TrimSpace(userEntry.Text); u != "" {
			v.Set("username", u)
		}
		if act := strings.TrimSpace(actionEntry.Text); act != "" {
			v.Set("action", act)
		}
		if catSel.Selected != "" && catSel.Selected != "All categories" {
			v.Set("category", catSel.Selected)
		}
		if sevSel.Selected != "" && sevSel.Selected != "All severities" {
			v.Set("severity", sevSel.Selected)
		}
		if resSel.Selected != "" && resSel.Selected != "All results" {
			v.Set("result", resSel.Selected)
		}
		if errorsOnlyCheck.Checked {
			v.Set("errors_only", "true")
		}
		if e := strings.TrimSpace(errEntry.Text); e != "" {
			v.Set("error", e)
		}
		if m := strings.TrimSpace(metaEntry.Text); m != "" {
			v.Set("metadata", m)
		}
		if t := strings.TrimSpace(traceEntry.Text); t != "" {
			v.Set("trace_id", t)
		}
		if h := strings.TrimSpace(hashEntry.Text); h != "" {
			v.Set("hash", h)
		}
		if f := strings.TrimSpace(fromEntry.Text); f != "" {
			v.Set("from", f)
		}
		if to := strings.TrimSpace(toEntry.Text); to != "" {
			v.Set("to", to)
		}
		if mn := strings.TrimSpace(minMsEntry.Text); mn != "" {
			v.Set("min_duration_ms", mn)
		}
		if mx := strings.TrimSpace(maxMsEntry.Text); mx != "" {
			v.Set("max_duration_ms", mx)
		}
		switch sortSel.Selected {
		case "Oldest first":
			v.Set("sort", "id_asc")
		case "Slowest first":
			v.Set("sort", "duration_desc")
		case "Fastest first":
			v.Set("sort", "duration_asc")
		}
		return "/audit?" + v.Encode()
	}

	var prevBtn, nextBtn *widget.Button
	load = func() {
		path := buildQuery()
		var eventsList []protocol.AuditEvent
		b.request("GET", path, nil, &eventsList, func() {
			lastEvents = eventsList
			var rows []record
			for _, ev := range eventsList {
				e := ev
				resCell := value(e.Result)
				if e.Result != "ok" {
					resCell.importance = widget.DangerImportance
				}
				sevCell := value(e.Severity)
				if e.Severity == "WARN" {
					sevCell.importance = widget.WarningImportance
				} else if e.Severity == "ERROR" || e.Severity == "CRITICAL" {
					sevCell.importance = widget.DangerImportance
				}
				tid := e.TraceID
				if len(tid) > 10 {
					tid = tid[:10] + "…"
				}
				dur := fmt.Sprintf("%d ms", e.DurationMs)
				rows = append(rows, record{
					key: fmt.Sprint(e.ID),
					cells: []cell{
						value(strconv.FormatInt(e.ID, 10)),
						value(e.At),
						sevCell,
						value(e.Category),
						value(e.Username),
						value(strconv.FormatInt(e.Device, 10)),
						value(e.Action),
						resCell,
						value(dur),
						value(tid),
					},
					activate: func() { inspectEvent(e) },
				})
			}
			list.set(rows)
			if prevBtn != nil {
				if offset > 0 {
					prevBtn.Enable()
				} else {
					prevBtn.Disable()
				}
			}
			limN, _ := strconv.Atoi(limitSel.Selected)
			if limN <= 0 {
				limN = 300
			}
			if nextBtn != nil {
				if len(eventsList) >= limN {
					nextBtn.Enable()
				} else {
					nextBtn.Disable()
				}
			}
			status.SetText(fmt.Sprintf("%d audit records (offset %d) - Double-click any row to inspect full trace, metadata & SHA-256 hash", len(eventsList), offset))
		})
	}

	catSel.OnChanged = func(string) { offset = 0; load() }
	sevSel.OnChanged = func(string) { offset = 0; load() }
	resSel.OnChanged = func(string) { offset = 0; load() }
	limitSel.OnChanged = func(string) { offset = 0; load() }
	sortSel.OnChanged = func(string) { offset = 0; load() }
	errorsOnlyCheck.OnChanged = func(bool) { offset = 0; load() }

	resetAll := func() {
		search.SetText("")
		userEntry.SetText("")
		if deviceID > 0 {
			deviceEntry.SetText(strconv.FormatInt(deviceID, 10))
		} else {
			deviceEntry.SetText("")
		}
		actionEntry.SetText("")
		errEntry.SetText("")
		metaEntry.SetText("")
		traceEntry.SetText("")
		hashEntry.SetText("")
		fromEntry.SetText("")
		toEntry.SetText("")
		minMsEntry.SetText("")
		maxMsEntry.SetText("")
		suppressTimeSync = true
		timeRangeSel.SetSelected("Any time")
		suppressTimeSync = false
		catSel.SetSelected("All categories")
		sevSel.SetSelected("All severities")
		resSel.SetSelected("All results")
		errorsOnlyCheck.SetChecked(false)
		sortSel.SetSelected("Newest first")
		offset = 0
		load()
	}

	fieldBox := func(label string, obj fyne.CanvasObject) fyne.CanvasObject {
		lbl := widget.NewLabel(label)
		lbl.TextStyle = fyne.TextStyle{Bold: true}
		return container.NewVBox(lbl, obj)
	}

	advPanel := container.NewVBox(
		widget.NewSeparator(),
		container.NewGridWithColumns(4,
			fieldBox("User / Initiator", userEntry),
			fieldBox("Device (ID / Name / IP)", deviceEntry),
			fieldBox("Action", actionEntry),
			fieldBox("Result", resSel),
		),
		container.NewGridWithColumns(4,
			fieldBox("Error Contains", errEntry),
			fieldBox("Metadata Contains", metaEntry),
			fieldBox("Trace / Request / Session", traceEntry),
			fieldBox("SHA-256 Hash", hashEntry),
		),
		container.NewGridWithColumns(4,
			fieldBox("From (UTC)", fromEntry),
			fieldBox("To (UTC)", toEntry),
			fieldBox("Min Duration (ms)", minMsEntry),
			fieldBox("Max Duration (ms)", maxMsEntry),
		),
		container.NewHBox(
			widget.NewLabel("Limit:"), limitSel,
			widget.NewLabel("Sort:"), sortSel,
			layout.NewSpacer(),
			widget.NewButtonWithIcon("Reset Filters", theme.ContentClearIcon(), resetAll),
			primary("Apply Filters", theme.SearchIcon(), func() { offset = 0; load() }),
		),
	)
	advPanel.Hide()

	var toggleFiltersBtn *widget.Button
	toggleFiltersBtn = widget.NewButtonWithIcon("Filters", theme.SearchReplaceIcon(), func() {
		if advPanel.Visible() {
			advPanel.Hide()
			toggleFiltersBtn.SetText("Filters")
		} else {
			advPanel.Show()
			toggleFiltersBtn.SetText("Hide Filters")
		}
	})

	exportCSV := widget.NewButton("Copy CSV", func() {
		var lines []string
		lines = append(lines, "ID,Time,Severity,Category,User,Device,Action,Result,Duration,TraceID")
		for _, r := range list.rows {
			var cols []string
			for _, c := range r.cells {
				cols = append(cols, strings.ReplaceAll(c.text, ",", ";"))
			}
			lines = append(lines, strings.Join(cols, ","))
		}
		fyne.CurrentApp().Clipboard().SetContent(strings.Join(lines, "\n"))
		status.SetText("Audit CSV copied to clipboard")
	})

	exportJSON := widget.NewButton("Copy JSON", func() {
		raw, _ := json.MarshalIndent(lastEvents, "", "  ")
		fyne.CurrentApp().Clipboard().SetContent(string(raw))
		status.SetText(fmt.Sprintf("Copied %d audit events as JSON", len(lastEvents)))
	})

	prevBtn = widget.NewButton("Prev", func() {
		limN, _ := strconv.Atoi(limitSel.Selected)
		if limN <= 0 {
			limN = 300
		}
		if offset >= limN {
			offset -= limN
		} else {
			offset = 0
		}
		load()
	})
	prevBtn.Disable()

	nextBtn = widget.NewButton("Next", func() {
		limN, _ := strconv.Atoi(limitSel.Selected)
		if limN <= 0 {
			limN = 300
		}
		offset += limN
		load()
	})
	nextBtn.Disable()

	leftFilters := container.NewHBox(
		timeRangeSel,
		catSel,
		sevSel,
		errorsOnlyCheck,
	)
	rightActions := container.NewHBox(
		toggleFiltersBtn,
		widget.NewButtonWithIcon("Clear", theme.ContentClearIcon(), resetAll),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load),
	)
	bar := container.NewVBox(
		search,
		container.NewBorder(nil, nil, leftFilters, rightActions, nil),
		advPanel,
	)
	footer := container.NewBorder(nil, nil, status, container.NewHBox(prevBtn, nextBtn, exportCSV, exportJSON), nil)
	load()
	return container.NewPadded(container.NewBorder(bar, footer, nil, nil, list.Container))
}

func (b *dashboard) agentConfigView(w *computerWindow) fyne.CanvasObject {
	hbEntry := widget.NewEntry()
	hbEntry.SetText(strconv.Itoa(configuration.DefaultHeartbeatSec))
	monEntry := widget.NewEntry()
	monEntry.SetText(strconv.Itoa(configuration.DefaultMonitorSec))
	status := widget.NewLabel("Access to Remote Desktop, Camera, and Microphone is governed centrally by IAM roles, groups, and policies.")

	load := func() {
		if !b.available(w.device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "agent.config.get"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				if resp.Config != nil {
					hbEntry.SetText(strconv.Itoa(resp.Config.HeartbeatSec))
					monEntry.SetText(strconv.Itoa(resp.Config.MonitorSec))
				}
				status.SetText("Loaded live agent configuration")
			})
		}()
	}

	saveBtn := primary("Apply Configuration", theme.ConfirmIcon(), func() {
		hb, _ := strconv.Atoi(hbEntry.Text)
		mon, _ := strconv.Atoi(monEntry.Text)
		go func() {
			_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{
				Op: "agent.config.set",
				Config: &protocol.AgentConfig{
					HeartbeatSec: hb,
					MonitorSec:   mon,
				},
			})
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, w)
				} else {
					status.SetText("Configuration applied at " + time.Now().Format("15:04:05"))
				}
			})
		}()
	})

	restartAgentBtn := widget.NewButtonWithIcon("Restart Agent", theme.ViewRefreshIcon(), func() {
		dialog.ShowConfirm("Restart Agent", "Restart the Noduno agent worker on "+w.device.Host+"? Active sessions will briefly reconnect.", func(ok bool) {
			if !ok {
				return
			}
			status.SetText("Restarting agent…")
			go func() {
				_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "agent.restart"})
				fyne.Do(func() {
					if err != nil {
						status.SetText("Restart error: " + err.Error())
					} else {
						status.SetText("Agent restart requested, Supervisor will restart worker in ~1s")
					}
				})
			}()
		}, w)
	})

	revokeBtn := widget.NewButtonWithIcon("Revoke Device Credential", theme.WarningIcon(), func() {
		dialog.ShowConfirm("Revoke Device", "Revoke authentication credentials for "+w.device.Host+"? The agent will be disconnected and unable to reconnect, while audit logs are preserved.", func(ok bool) {
			if !ok {
				return
			}
			b.request("POST", fmt.Sprintf("/devices/%d/revoke", w.device.ID), nil, nil, func() {
				status.SetText("Device credential revoked and decommissioned")
				b.refresh()
			})
		}, w)
	})
	revokeBtn.Importance = widget.DangerImportance

	removeBtn := widget.NewButtonWithIcon("Remove Device Record", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Remove Device", "Stop accepting reports from "+w.device.Host+" and delete this device record? Audit logs are preserved.", func(ok bool) {
			if !ok {
				return
			}
			b.request("DELETE", fmt.Sprintf("/devices/%d", w.device.ID), nil, nil, func() {
				w.Close()
				b.refresh()
			})
		}, w)
	})
	removeBtn.Importance = widget.DangerImportance

	uninstallBtn := widget.NewButtonWithIcon("Uninstall Agent & Wipe", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Uninstall Agent & Wipe", "Completely uninstall the Noduno agent from "+w.device.Host+" (stops service, removes all agent files leaving zero traces, and removes device record while keeping server audit logs)?", func(ok bool) {
			if !ok {
				return
			}
			status.SetText("Triggering full agent uninstall and wipe...")
			go func() {
				_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "agent.uninstall"})
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, w)
						status.SetText("Uninstall error: " + err.Error())
						return
					}
					status.SetText("Agent uninstall started on " + w.device.Host + ". Removing record...")
					b.request("DELETE", fmt.Sprintf("/devices/%d", w.device.ID), nil, nil, func() {
						w.Close()
						b.refresh()
					})
				})
			}()
		}, w)
	})
	uninstallBtn.Importance = widget.DangerImportance

	form := widget.NewForm(
		widget.NewFormItem("Heartbeat interval (s)", hbEntry),
		widget.NewFormItem("Monitoring interval (s)", monEntry),
		widget.NewFormItem("Access Control", widget.NewLabel("Managed centrally via Access Control (Roles, Groups & Policies)")),
	)
	load()
	return container.NewPadded(container.NewVBox(
		widget.NewCard("Agent Configuration, "+w.device.Host, "Version "+w.device.Version, container.NewVBox(
			form,
			container.NewHBox(saveBtn, widget.NewButton("Reload", load), restartAgentBtn),
			status,
		)),
		widget.NewCard("Danger Zone", "Audit logs are always preserved on the server.", container.NewHBox(revokeBtn, removeBtn, uninstallBtn)),
	))
}
