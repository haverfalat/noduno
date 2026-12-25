package sysmgmt

import (
	"fmt"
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

	"noduno/pkg/protocol"
)

func (b *Handler) diagnosticsView(w state.DeviceContext) fyne.CanvasObject {

	target := widget.NewEntry()
	target.SetPlaceHolder("Hostname or IP (e.g. 1.1.1.1 or google.com)")
	target.SetText("1.1.1.1")
	toolSel := widget.NewSelect([]string{"ping", "dns", "traceroute"}, nil)
	toolSel.SetSelected("ping")
	diagOut := widget.NewMultiLineEntry()
	diagOut.SetPlaceHolder("Diagnostic output will appear here…")
	diagStatus := widget.NewLabel("Ready")
	runDiag := ui.Primary("Run", theme.MediaPlayIcon(), func() {
		if !b.Available(w.Device, "sysmgmt") {
			diagStatus.SetText("Device offline or agent update required")
			return
		}
		diagStatus.SetText("Running " + toolSel.Selected + " " + target.Text + "…")
		go func() {
			resp, err := b.SysMgmtCallTimeout(w.Device.ID, protocol.SysMgmtFrame{
				Op: "net.diag", DiagTool: toolSel.Selected, DiagTarget: target.Text,
			}, 30*time.Second)
			fyne.Do(func() {
				if err != nil {
					diagStatus.SetText("Error: " + err.Error())
					return
				}
				diagOut.SetText(resp.DiagOutput)
				diagStatus.SetText("Completed at " + time.Now().Format("15:04:05"))
			})
		}()
	})
	diagTab := container.NewBorder(
		container.NewBorder(nil, nil, toolSel, runDiag, target),
		diagStatus, nil, nil, diagOut,
	)

	connList := ui.NewRecordList([]string{"Proto", "Local", "Remote", "State", "PID", "Process"}, "Click Refresh to load active connections")
	connSearch := ui.NewSearch("Filter connections", func(q string) { connList.Filter(q) })
	connStatus := widget.NewLabel("Ready")
	loadConns := func() {
		if !b.Available(w.Device, "sysmgmt") {
			connStatus.SetText("Device offline or agent update required")
			return
		}
		connStatus.SetText("Loading connections…")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "net.conns"})
			fyne.Do(func() {
				if err != nil {
					connStatus.SetText("Error: " + err.Error())
					return
				}
				var rows []ui.Record
				for i, c := range resp.Connections {
					rows = append(rows, ui.Record{
						Key:   fmt.Sprint(i),
						Cells: []ui.Cell{ui.Value(c.Proto), ui.Value(c.Local), ui.Value(c.Remote), ui.Value(c.State), ui.Value(strconv.Itoa(int(c.PID))), ui.Value(c.Proc)},
					})
				}
				connList.Set(rows)
				connStatus.SetText(fmt.Sprintf("%d active connections", len(resp.Connections)))
			})
		}()
	}
	connTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadConns), connSearch),
		connStatus, nil, nil, connList.Container,
	)

	secBody := container.NewVBox(widget.NewLabel("Click Check Security to inspect firewall, protection, and updates."))
	loadSec := func() {
		if !b.Available(w.Device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "sec.status"})
			fyne.Do(func() {
				if err != nil || resp.Security == nil {
					return
				}
				secBody.Objects = []fyne.CanvasObject{
					ui.Facts("Security Posture", "Firewall", resp.Security.Firewall, "Protection / AV", resp.Security.AV, "Updates", resp.Security.Updates),
				}
				secBody.Refresh()
			})
		}()
	}
	secTab := container.NewBorder(
		container.NewHBox(ui.Heading("Security Status"), layout.NewSpacer(), widget.NewButtonWithIcon("Check Security", theme.ViewRefreshIcon(), loadSec)),
		nil, nil, nil, container.NewVScroll(secBody),
	)

	sub := container.NewAppTabs(
		container.NewTabItem("Network Diagnostics", container.NewPadded(diagTab)),
		container.NewTabItem("Connections", container.NewPadded(connTab)),
		container.NewTabItem("Security", container.NewPadded(secTab)),
	)
	sub.OnSelected = func(item *container.TabItem) {
		switch item.Text {
		case "Connections":
			loadConns()
		case "Security":
			loadSec()
		}
	}
	return sub
}

func (b *Handler) systemToolsView(w state.DeviceContext) fyne.CanvasObject {

	appList := ui.NewRecordList([]string{"Application", "Version", "Publisher", "Location"}, "Click Refresh to load installed apps")
	appSearch := ui.NewSearch("Filter applications", func(q string) { appList.Filter(q) })
	appStatus := widget.NewLabel("Ready")
	loadApps := func() {
		if !b.Available(w.Device, "sysmgmt") {
			return
		}
		appStatus.SetText("Loading applications…")
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "apps.list"})
			fyne.Do(func() {
				if err != nil {
					appStatus.SetText("Error: " + err.Error())
					return
				}
				var rows []ui.Record
				for i, a := range resp.Apps {
					rows = append(rows, ui.Record{Key: fmt.Sprint(i), Cells: []ui.Cell{ui.Value(a.Name), ui.Value(a.Version), ui.Value(a.Publisher), ui.Value(a.Location)}})
				}
				appList.Set(rows)
				appStatus.SetText(fmt.Sprintf("%d installed applications", len(resp.Apps)))
			})
		}()
	}
	appsTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadApps), appSearch),
		appStatus, nil, nil, appList.Container,
	)

	startList := ui.NewRecordList([]string{"Name", "Scope", "Path / Command"}, "Click Refresh to load startup items")
	startSearch := ui.NewSearch("Filter startup items", func(q string) { startList.Filter(q) })
	loadStartup := func() {
		if !b.Available(w.Device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "startup.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []ui.Record
				for i, s := range resp.StartupList {
					rows = append(rows, ui.Record{Key: fmt.Sprint(i), Cells: []ui.Cell{ui.Value(s.Name), ui.Value(s.Scope), ui.Value(s.Command)}})
				}
				startList.Set(rows)
			})
		}()
	}
	startupTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadStartup), startSearch),
		nil, nil, nil, startList.Container,
	)

	taskList := ui.NewRecordList([]string{"Task", "Status", "Schedule", "Command"}, "Click Refresh to load scheduled tasks")
	loadTasks := func() {
		if !b.Available(w.Device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "tasks.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []ui.Record
				for i, t := range resp.Tasks {
					rows = append(rows, ui.Record{Key: fmt.Sprint(i), Cells: []ui.Cell{ui.Value(t.Name), ui.Value(t.Status), ui.Value(t.Schedule), ui.Value(t.Command)}})
				}
				taskList.Set(rows)
			})
		}()
	}
	tasksTab := container.NewBorder(
		container.NewHBox(ui.Heading("Scheduled Tasks"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadTasks)),
		nil, nil, nil, taskList.Container,
	)

	logList := ui.NewRecordList([]string{"Time", "Level", "Source", "Message"}, "Click Refresh to load recent OS event logs")
	logSearch := ui.NewSearch("Filter event logs", func(q string) { logList.Filter(q) })
	loadLogs := func() {
		if !b.Available(w.Device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "logs.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []ui.Record
				for i, l := range resp.Logs {
					rows = append(rows, ui.Record{Key: fmt.Sprint(i), Cells: []ui.Cell{ui.Value(l.Time), ui.Value(l.Level), ui.Value(l.Source), ui.Value(l.Message)}})
				}
				logList.Set(rows)
			})
		}()
	}
	logsTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadLogs), logSearch),
		nil, nil, nil, logList.Container,
	)

	pwrStatus := widget.NewLabel("Choose a power action for " + w.Device.Host)
	powerBtn := func(label, action string, danger bool) *widget.Button {
		btn := widget.NewButton(label, func() {
			dialog.ShowConfirm("Power Management", fmt.Sprintf("Execute %s on %s?", label, w.Device.Host), func(ok bool) {
				if !ok {
					return
				}
				pwrStatus.SetText("Sending " + action + "…")
				go func() {
					_, err := b.SysMgmtCall(w.Device.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: action})
					fyne.Do(func() {
						if err != nil {
							pwrStatus.SetText("Error: " + err.Error())
						} else {
							pwrStatus.SetText("Power action '" + action + "' initiated")
						}
					})
				}()
			}, w)
		})
		if danger {
			btn.Importance = widget.DangerImportance
		}
		return btn
	}
	powerTab := container.NewVBox(
		widget.NewCard("Power Management, "+w.Device.Host, "All power actions are audited and require confirmation.", container.NewVBox(
			container.NewHBox(
				powerBtn("Sleep", "sleep", false),
				powerBtn("Hibernate", "hibernate", false),
				powerBtn("Restart", "restart", true),
				powerBtn("Shut Down", "shutdown", true),
			),
			pwrStatus,
		)),
	)

	tools := container.NewAppTabs(
		container.NewTabItem("Applications", container.NewPadded(appsTab)),
		container.NewTabItem("Startup", container.NewPadded(startupTab)),
		container.NewTabItem("Task Scheduler", container.NewPadded(tasksTab)),
		container.NewTabItem("Event Viewer", container.NewPadded(logsTab)),
		container.NewTabItem("Power", container.NewPadded(powerTab)),
	)
	tools.OnSelected = func(item *container.TabItem) {
		switch item.Text {
		case "Applications":
			loadApps()
		case "Startup":
			loadStartup()
		case "Task Scheduler":
			loadTasks()
		case "Event Viewer":
			loadLogs()
		}
	}
	loadApps()
	return tools
}
