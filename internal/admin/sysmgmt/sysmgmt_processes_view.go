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
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/protocol"
)

func (b *Handler) sysMgmtCall(deviceID int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error) {
	stream, err := b.API.OpenSession(deviceID, "sysmgmt")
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

func (b *Handler) processesView(w state.DeviceContext) fyne.CanvasObject {
	list := ui.NewRecordList([]string{"PID", "PPID", "Name", "User", "CPU %", "Memory", "Disk R/W", "Flags", "Command"}, "Click Refresh to load processes")
	status := widget.NewLabel("Ready")
	search := ui.NewSearch("Filter processes by name, user, PID or command", func(q string) { list.Filter(q) })

	var procs []protocol.ProcessDetail
	load := func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Loading processesâ€¦")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "proc.list"})
			fyne.Do(func() {
				if err != nil {
					status.SetText("Error: " + err.Error())
					return
				}
				procs = resp.Processes
				var rows []ui.Record
				for _, p := range procs {
					flag := ""
					if p.Critical {
						flag = "SYSTEM"
					}
					rows = append(rows, ui.Record{
						Key: strconv.Itoa(int(p.PID)),
						Cells: []ui.Cell{
							ui.Value(strconv.Itoa(int(p.PID))),
							ui.Value(strconv.Itoa(int(p.PPID))),
							ui.Value(p.Name),
							ui.Value(p.User),
							{Text: fmt.Sprintf("%.1f%%", p.CPU), SortValue: fmt.Sprintf("%08.2f", p.CPU)},
							{Text: fmt.Sprintf("%s (%.1f%%)", adminfiles.TransferSize(int64(p.MemBytes)), p.MemPct), SortValue: fmt.Sprintf("%020d", p.MemBytes)},
							ui.Value(adminfiles.TransferSize(int64(p.DiskRead)) + " / " + adminfiles.TransferSize(int64(p.DiskWrite))),
							ui.Value(flag),
							ui.Value(p.Command),
						},
					})
				}
				list.Set(rows)
				status.SetText(fmt.Sprintf("%d processes, Updated %s", len(procs), time.Now().Format("15:04:05")))
			})
		}()
	}

	killSelected := func(force bool) {
		sel := list.Selection.Selected(list.SourceKeys())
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
						_, _ = b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "proc.kill", PID: int32(pid), Force: force})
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

func (b *Handler) servicesView(w state.DeviceContext) fyne.CanvasObject {
	list := ui.NewRecordList([]string{"Service", "Display Name", "Status", "Startup", "Description"}, "Click Refresh to load services")
	status := widget.NewLabel("Ready")
	search := ui.NewSearch("Filter services", func(q string) { list.Filter(q) })
	onlyFailed := false

	var svcs []protocol.ServiceInfo
	render := func() {
		var rows []ui.Record
		for _, s := range svcs {
			if onlyFailed && s.Status != "failed" {
				continue
			}
			stCell := ui.Value(s.Status)
			if s.Status == "running" {
				stCell.Importance = widget.SuccessImportance
			} else if s.Status == "failed" {
				stCell.Importance = widget.DangerImportance
			}
			rows = append(rows, ui.Record{
				Key:   s.Name,
				Cells: []ui.Cell{ui.Value(s.Name), ui.Value(s.DisplayName), stCell, ui.Value(s.Startup), ui.Value(s.Description)},
			})
		}
		list.Set(rows)
	}

	load := func() {
		if !b.Available(w.Device, "sysmgmt") {
			status.SetText("Device offline or agent update required")
			return
		}
		status.SetText("Loading servicesâ€¦")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "svc.list"})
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
		sel := list.Selection.Selected(list.SourceKeys())
		if len(sel) != 1 {
			dialog.ShowInformation("Select service", "Select one service first.", w)
			return
		}
		name := sel[0]
		status.SetText("Running " + op + " on " + name + "â€¦")
		go func() {
			_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: op, Service: name})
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
