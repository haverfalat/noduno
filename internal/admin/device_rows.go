package admin

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"noduno/pkg/protocol"
)

type deviceList struct {
	*recordList
	rows     []protocol.Device
	selected int64
	compact  bool
}

func (b *dashboard) computerList() fyne.CanvasObject {
	compact := isNarrowWindow(b.Window)
	headers := []string{"Computer", "Status", "State / Locks", "OS", "Agent", "CPU", "RAM", "Disk", "Group", "Last seen (UTC)"}
	if compact {
		headers = []string{"Computer", "Status", "Group"}
	}
	d := &deviceList{recordList: newRecordList(headers, "No devices to display"), compact: compact}
	b.devices = d
	d.Changed = func(key string) {
		id, _ := strconv.ParseInt(key, 10, 64)
		d.selected = id
		b.selectDevice(id)
		if b.syncBulk != nil {
			b.syncBulk()
		}
	}
	d.Menu = func() []*fyne.MenuItem {
		device, ok := b.selected()
		if !ok {
			return nil
		}
		openTab := func(title string) {
			b.selectDevice(device.ID)
			b.deviceDetails(device)
			if cw := b.details[device.ID]; cw != nil && cw.tabs != nil {
				for idx, item := range cw.tabs.Items {
					if item.Text == title {
						cw.tabs.SelectIndex(idx)
						break
					}
				}
			}
		}

		details := fyne.NewMenuItem("Open Details", func() { b.deviceDetails(device) })
		surveillance := fyne.NewMenuItem("Surveillance", func() { openTab("Surveillance") })
		remoteDesktop := fyne.NewMenuItem("Remote Desktop", func() {
			b.selectDevice(device.ID)
			b.deviceDetails(device)
			if cw := b.details[device.ID]; cw != nil && cw.screen != nil {
				cw.screen.start()
			}
		})
		terminal := fyne.NewMenuItem("Terminal", func() { b.selectDevice(device.ID); b.deviceDetails(device); b.openTerminal(b.details[device.ID]) })
		files := fyne.NewMenuItem("File Browser", func() { b.selectDevice(device.ID); b.deviceDetails(device); b.openFiles(b.details[device.ID]) })
		camera := fyne.NewMenuItem("Camera", func() {
			b.selectDevice(device.ID)
			b.deviceDetails(device)
			if cw := b.details[device.ID]; cw != nil && cw.camera != nil {
				cw.camera.start()
			}
		})
		audio := fyne.NewMenuItem("Audio", func() { openTab("Audio") })
		procs := fyne.NewMenuItem("Processes", func() { openTab("Processes") })
		svcs := fyne.NewMenuItem("Services", func() { openTab("Services") })

		surveillance.Disabled = !device.Online
		remoteDesktop.Disabled = !b.available(device, "screen")
		terminal.Disabled = !b.available(device, "terminal")
		files.Disabled = !b.available(device, "files")
		camera.Disabled = !b.available(device, "camera")
		audio.Disabled = !b.available(device, "audio")
		procs.Disabled = !b.available(device, "sysmgmt")
		svcs.Disabled = !b.available(device, "sysmgmt")

		copyInfo := fyne.NewMenuItem("Copy Device Info", func() {
			var ips []string
			if device.Report != nil {
				for _, n := range device.Report.Interfaces {
					ips = append(ips, n.Addresses...)
				}
			}
			info := fmt.Sprintf("%s (ID=%d) | %s/%s | v%s | IPs=[%s]", device.Host, device.ID, device.OS, device.Arch, device.Version, strings.Join(ips, ", "))
			fyne.CurrentApp().Clipboard().SetContent(info)
			if b.status != nil {
				b.status.SetText("Copied info for " + device.Host)
			}
		})

		restartAgent := fyne.NewMenuItem("Restart Agent", func() {
			dialog.ShowConfirm("Restart Agent", "Restart the Noduno agent service on "+device.Host+"?", func(yes bool) {
				if !yes {
					return
				}
				go func() {
					st, err := b.api.OpenSession(device.ID, "sysmgmt")
					if err != nil {
						fyne.Do(func() { dialog.ShowError(err, b.Window) })
						return
					}
					defer st.Close()
					_ = st.WriteJSON(protocol.SysMgmtFrame{ID: protocol.NewID(), Op: "agent.restart"})
					fyne.Do(func() {
						if b.status != nil {
							b.status.SetText("Agent restart requested for " + device.Host)
						}
					})
				}()
			}, b.Window)
		})
		restartAgent.Disabled = !b.available(device, "sysmgmt")

		restrictDevice := fyne.NewMenuItem("Restrictions / Lock", func() {
			b.openLockDialog(b.Window, device)
		})
		restrictDevice.Disabled = !b.available(device, "sysmgmt")

		castDemo := fyne.NewMenuItem("Cast Screen", func() {
			sel := b.selectedDevices()
			if len(sel) == 0 {
				sel = []protocol.Device{device}
			}
			b.openDemoCastDialog(b.Window, sel)
		})
		castDemo.Disabled = !b.available(device, "sysmgmt")

		items := []*fyne.MenuItem{
			details,
			surveillance,
			remoteDesktop,
			terminal,
			files,
			camera,
			audio,
			fyne.NewMenuItemSeparator(),
			procs,
			svcs,
			copyInfo,
			fyne.NewMenuItemSeparator(),
			restrictDevice,
			castDemo,
			restartAgent,
		}
		if sel := b.selectedDevices(); len(sel) > 0 {
			items = append(items, fyne.NewMenuItemSeparator())
			for _, act := range bulkRegistry() {
				if act.ID == "notify.popup" || act.ID == "device.restrict" || act.ID == "term.run" || act.ID == "files.upload" || act.ID == "sys.power" {
					a := act
					items = append(items, fyne.NewMenuItem("Bulk: "+a.Name, func() { b.openBulkActionDialog(a, b.selectedDevices()) }))
				}
			}
		}
		return items
	}
	return d.Container
}

func (b *dashboard) devicePlatform(d protocol.Device) string {
	if d.OS == "windows" && b.available(d, "screen") {
		return "Windows Desktop"
	}
	return platform(d.OS)
}

func deviceStateCell(dev protocol.Device) cell {
	if dev.Report == nil || !dev.Online {
		return value("-")
	}
	var tags []string
	imp := widget.MediumImportance
	if dev.Report.DemoActive {
		mode := "Win"
		if dev.Report.DemoMode == "fullscreen" {
			mode = "FS"
		}
		tags = append(tags, "Casting ("+mode+")")
		imp = widget.WarningImportance
	}
	if ls := dev.Report.LockState; ls != nil {
		if ls.InternetDisabled {
			tags = append(tags, "Net Off")
			if imp == widget.MediumImportance {
				imp = widget.WarningImportance
			}
		}
		if ls.ScreenLocked {
			tags = append(tags, "Locked")
			imp = widget.DangerImportance
		}
		if ls.InputLocked {
			tags = append(tags, "Input Off")
			if imp == widget.MediumImportance {
				imp = widget.WarningImportance
			}
		}
		if ls.MonitorOff {
			tags = append(tags, "Blackout")
			imp = widget.DangerImportance
		}
	}
	if len(tags) == 0 {
		return value("Normal")
	}
	return cell{Text: strings.Join(tags, ", "), Importance: imp}
}

func (b *dashboard) deviceRecords(rows []protocol.Device) []record {
	result := make([]record, 0, len(rows))
	for _, d := range rows {
		dev := d
		cpuStr, ramStr, diskStr := "Unavailable", "Unavailable", "Unavailable"
		if dev.Report != nil && dev.Report.Metrics != nil {
			m := dev.Report.Metrics
			cpuStr = fmt.Sprintf("%.0f%%", m.CPUPct)
			ramStr = fmt.Sprintf("%.0f%%", m.MemPct)
			diskStr = fmt.Sprintf("%.0f%%", m.DiskPct)
		}
		ver := dev.Version
		if ver == "" {
			ver = "Unavailable"
		}
		verCell := value(ver)
		if rel, ok := b.releaseFor(dev.OS, dev.Arch); ok && rel.Version != "" && dev.Version != rel.Version {
			verCell = cell{Text: ver + " ↑ " + rel.Version, Importance: widget.WarningImportance}
		}
		cells := []cell{
			value(dev.Host),
			connection(dev.Online),
			deviceStateCell(dev),
			value(b.devicePlatform(dev)),
			verCell,
			value(cpuStr),
			value(ramStr),
			value(diskStr),
			value(dev.Group),
			value(dev.LastSeen),
		}
		if b.devices != nil && b.devices.compact {
			cells = []cell{
				value(dev.Host),
				connection(dev.Online),
				value(dev.Group),
			}
		}
		result = append(result, record{
			Key:      strconv.FormatInt(dev.ID, 10),
			Cells:    cells,
			Activate: func() { b.deviceDetails(dev) },
		})
	}
	return result
}

func (b *dashboard) setDevices(rows []protocol.Device) {
	b.devices.rows = rows
	b.devices.recordList.Set(b.deviceRecords(rows))
	b.syncDeviceGrid(rows)
	if b.syncBulk != nil {
		b.syncBulk()
	}
	if b.fleetSummary != nil {
		var totalN, onlineN, offlineN int
		for _, d := range b.data.Devices {
			if b.filter != nil && b.filter.Selected != "" && b.filter.Selected != allGroups && b.filter.Selected != d.Group {
				continue
			}
			totalN++
			if d.Online {
				onlineN++
			} else {
				offlineN++
			}
		}
		b.fleetSummary.SetText(fmt.Sprintf("%d devices, %d online, %d offline", totalN, onlineN, offlineN))
	}
	b.syncInspector()
	if b.collabSummary != nil {
		var castN, netN, lockN, inputN, blackN int
		for _, d := range rows {
			if !d.Online || d.Report == nil {
				continue
			}
			if d.Report.DemoActive {
				castN++
			}
			if ls := d.Report.LockState; ls != nil {
				if ls.InternetDisabled {
					netN++
				}
				if ls.ScreenLocked {
					lockN++
				}
				if ls.InputLocked {
					inputN++
				}
				if ls.MonitorOff {
					blackN++
				}
			}
		}
		var parts []string
		if castN > 0 {
			parts = append(parts, fmt.Sprintf("%d casting", castN))
		}
		if netN > 0 {
			parts = append(parts, fmt.Sprintf("%d net off", netN))
		}
		if lockN > 0 {
			parts = append(parts, fmt.Sprintf("%d locked", lockN))
		}
		if inputN > 0 {
			parts = append(parts, fmt.Sprintf("%d input off", inputN))
		}
		if blackN > 0 {
			parts = append(parts, fmt.Sprintf("%d blackout", blackN))
		}
		if len(parts) == 0 {
			wasVisible := b.collabSummary.Visible()
			b.collabSummary.SetText("")
			b.collabSummary.Hide()
			if wasVisible && b.devicesTop != nil {
				b.devicesTop.Refresh()
			}
		} else {
			wasHidden := !b.collabSummary.Visible()
			b.collabSummary.SetText("Active: " + strings.Join(parts, ", "))
			b.collabSummary.Show()
			if wasHidden && b.devicesTop != nil {
				b.devicesTop.Refresh()
			}
		}
	}
}
