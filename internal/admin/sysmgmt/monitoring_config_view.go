package sysmgmt

import (
	"fmt"
	adminfiles "noduno/internal/admin/files"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

func (b *Handler) monitoringView(w state.DeviceContext) fyne.CanvasObject {
	cpuBar, memBar, diskBar := widget.NewProgressBar(), widget.NewProgressBar(), widget.NewProgressBar()
	summary := widget.NewLabel("Loading metricsâ€¦")
	connList := ui.NewRecordList([]string{"Time (UTC)", "Event", "Duration", "Version", "IP"}, "No connection events recorded")
	histList := ui.NewRecordList([]string{"Time (UTC)", "CPU %", "RAM %", "Disk %", "Net Rx", "Net Tx", "Battery", "Temp"}, "No metric samples yet")

	updateLive := func() {
		if w.Device.Report != nil && w.Device.Report.Metrics != nil {
			m := w.Device.Report.Metrics
			cpuBar.SetValue(min(1, m.CPUPct/100))
			memBar.SetValue(min(1, m.MemPct/100))
			diskBar.SetValue(min(1, m.DiskPct/100))
			batt := "N/A"
			if m.BatteryPct >= 0 {
				batt = fmt.Sprintf("%d%%", m.BatteryPct)
			}
			summary.SetText(fmt.Sprintf("CPU %.1f%%, RAM %.1f%%, Disk %.1f%%, Net %s/s â†“ %s/s â†‘, Procs %d, Battery %s, Uptime %dh",
				m.CPUPct, m.MemPct, m.DiskPct, adminfiles.TransferSize(m.NetRxBps), adminfiles.TransferSize(m.NetTxBps), m.ActiveProcs, batt, m.UptimeSec/3600))
		}
	}

	load := func() {
		updateLive()
		var hist protocol.DeviceHistory
		b.Request("GET", fmt.Sprintf("/devices/%d/history", w.Device.ID), nil, &hist, func() {
			var cRows []ui.Record
			for _, e := range hist.Connections {
				dur := ""
				if e.DurationS > 0 {
					dur = fmt.Sprintf("%ds", e.DurationS)
				}
				cRows = append(cRows, ui.Record{
					Key:   fmt.Sprint(e.ID),
					Cells: []ui.Cell{ui.Value(e.At), ui.Value(e.Event), ui.Value(dur), ui.Value(e.Version), ui.Value(e.IP)},
				})
			}
			connList.Set(cRows)
			var mRows []ui.Record
			for i, pt := range hist.Metrics {
				batt := "Unavailable"
				if pt.BatteryPct >= 0 {
					batt = fmt.Sprintf("%d%%", pt.BatteryPct)
				}
				temp := "Unavailable"
				if pt.TempC > 0 {
					temp = fmt.Sprintf("%.1fÂ°C", pt.TempC)
				}
				mRows = append(mRows, ui.Record{
					Key: fmt.Sprint(i),
					Cells: []ui.Cell{
						ui.Value(pt.At),
						ui.Value(fmt.Sprintf("%.1f%%", pt.CPUPct)),
						ui.Value(fmt.Sprintf("%.1f%%", pt.MemPct)),
						ui.Value(fmt.Sprintf("%.1f%%", pt.DiskPct)),
						ui.Value(adminfiles.TransferSize(pt.NetRxBps) + "/s"),
						ui.Value(adminfiles.TransferSize(pt.NetTxBps) + "/s"),
						ui.Value(batt),
						ui.Value(temp),
					},
				})
			}
			histList.Set(mRows)
		})
	}

	gauges := container.NewVBox(
		container.NewHBox(ui.Heading("Real-Time Resource Monitoring"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load)),
		summary,
		container.NewGridWithColumns(3,
			ui.PanelCard("CPU", "", cpuBar),
			ui.PanelCard("Memory", "", memBar),
			ui.PanelCard("Storage", "", diskBar),
		),
	)
	split := container.NewVSplit(histList.Container, connList.Container)
	split.Offset = 0.55
	load()

	stopMon := make(chan struct{})
	w.AddOnClose(func() { close(stopMon) })
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stopMon:
				return
			case <-tick.C:
				fyne.Do(func() {
					if sel := w.Tabs.Selected(); sel != nil && sel.Text == "Monitoring" {
						load()
					}
				})
			}
		}
	}()
	return container.NewPadded(container.NewBorder(gauges, nil, nil, nil, split))
}

func (b *Handler) agentConfigView(w state.DeviceContext) fyne.CanvasObject {
	hbEntry := widget.NewEntry()
	hbEntry.SetText(strconv.Itoa(configuration.DefaultHeartbeatSec))
	monEntry := widget.NewEntry()
	monEntry.SetText(strconv.Itoa(configuration.DefaultMonitorSec))
	status := widget.NewLabel("Access to Remote Desktop, Camera, and Microphone is governed centrally by IAM roles, groups, and policies.")

	load := func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "agent.config.get"})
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

	saveBtn := ui.Primary("Apply Configuration", theme.ConfirmIcon(), func() {
		hb, _ := strconv.Atoi(hbEntry.Text)
		mon, _ := strconv.Atoi(monEntry.Text)
		go func() {
			_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{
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
		dialog.ShowConfirm("Restart Agent", "Restart the Noduno agent worker on "+w.Device.Host+"? Active sessions will briefly reconnect.", func(ok bool) {
			if !ok {
				return
			}
			status.SetText("Restarting agentâ€¦")
			go func() {
				_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "agent.restart"})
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
		dialog.ShowConfirm("Revoke Device", "Revoke authentication credentials for "+w.Device.Host+"? The agent will be disconnected and unable to reconnect, while audit logs are preserved.", func(ok bool) {
			if !ok {
				return
			}
			b.Request("POST", fmt.Sprintf("/devices/%d/revoke", w.Device.ID), nil, nil, func() {
				status.SetText("Device credential revoked and decommissioned")
				b.Refresh()
			})
		}, w)
	})
	revokeBtn.Importance = widget.DangerImportance

	removeBtn := widget.NewButtonWithIcon("Remove Device Record", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Remove Device", "Stop accepting reports from "+w.Device.Host+" and delete this device record? Audit logs are preserved.", func(ok bool) {
			if !ok {
				return
			}
			b.Request("DELETE", fmt.Sprintf("/devices/%d", w.Device.ID), nil, nil, func() {
				w.Close()
				b.Refresh()
			})
		}, w)
	})
	removeBtn.Importance = widget.DangerImportance

	uninstallBtn := widget.NewButtonWithIcon("Uninstall Agent & Wipe", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Uninstall Agent & Wipe", "Completely uninstall the Noduno agent from "+w.Device.Host+" (stops service, removes all agent files leaving zero traces, and removes device record while keeping server audit logs)?", func(ok bool) {
			if !ok {
				return
			}
			status.SetText("Triggering full agent uninstall and wipe...")
			go func() {
				_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "agent.uninstall"})
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(err, w)
						status.SetText("Uninstall error: " + err.Error())
						return
					}
					status.SetText("Agent uninstall started on " + w.Device.Host + ". Removing record...")
					b.Request("DELETE", fmt.Sprintf("/devices/%d", w.Device.ID), nil, nil, func() {
						w.Close()
						b.Refresh()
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
		b.deviceProfilePanel(w),
		ui.PanelCard("Agent Configuration, "+w.Device.Host, "Version "+w.Device.Version, container.NewVBox(
			form,
			container.NewHBox(saveBtn, widget.NewButton("Reload", load), restartAgentBtn),
			status,
		)),
		ui.PanelCard("Danger Zone", "Audit logs are always preserved on the server.", container.NewHBox(revokeBtn, removeBtn, uninstallBtn)),
	))
}
