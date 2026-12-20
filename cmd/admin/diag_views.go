package main

import (
	"fmt"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/protocol"
)

func (b *dashboard) diagnosticsView(w *computerWindow) fyne.CanvasObject {
	// Sub-tab 1: Network Diagnostics (ping / dns / traceroute)
	target := widget.NewEntry()
	target.SetPlaceHolder("Hostname or IP (e.g. 1.1.1.1 or google.com)")
	target.SetText("1.1.1.1")
	toolSel := widget.NewSelect([]string{"ping", "dns", "traceroute"}, nil)
	toolSel.SetSelected("ping")
	diagOut := widget.NewMultiLineEntry()
	diagOut.SetPlaceHolder("Diagnostic output will appear here…")
	diagStatus := widget.NewLabel("Ready")
	runDiag := primary("Run", theme.MediaPlayIcon(), func() {
		if !b.available(w.device, "sysmgmt") {
			diagStatus.SetText("Device offline or agent update required")
			return
		}
		diagStatus.SetText("Running " + toolSel.Selected + " " + target.Text + "…")
		go func() {
			resp, err := b.sysMgmtCallTimeout(w.device.ID, protocol.SysMgmtFrame{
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

	// Sub-tab 2: Active Connections Viewer
	connList := newRecordList([]string{"Proto", "Local", "Remote", "State", "PID", "Process"}, "Click Refresh to load active connections")
	connSearch := newSearch("Filter connections", func(q string) { connList.filter(q) })
	connStatus := widget.NewLabel("Ready")
	loadConns := func() {
		if !b.available(w.device, "sysmgmt") {
			connStatus.SetText("Device offline or agent update required")
			return
		}
		connStatus.SetText("Loading connections…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "net.conns"})
			fyne.Do(func() {
				if err != nil {
					connStatus.SetText("Error: " + err.Error())
					return
				}
				var rows []record
				for i, c := range resp.Connections {
					rows = append(rows, record{
						key:   fmt.Sprint(i),
						cells: []cell{value(c.Proto), value(c.Local), value(c.Remote), value(c.State), value(strconv.Itoa(int(c.PID))), value(c.Proc)},
					})
				}
				connList.set(rows)
				connStatus.SetText(fmt.Sprintf("%d active connections", len(resp.Connections)))
			})
		}()
	}
	connTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadConns), connSearch),
		connStatus, nil, nil, connList.Container,
	)

	// Sub-tab 3: Security Status
	secBody := container.NewVBox(widget.NewLabel("Click Check Security to inspect firewall, protection, and updates."))
	loadSec := func() {
		if !b.available(w.device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "sec.status"})
			fyne.Do(func() {
				if err != nil || resp.Security == nil {
					return
				}
				secBody.Objects = []fyne.CanvasObject{
					facts("Security Posture", "Firewall", resp.Security.Firewall, "Protection / AV", resp.Security.AV, "Updates", resp.Security.Updates),
				}
				secBody.Refresh()
			})
		}()
	}
	secTab := container.NewBorder(
		container.NewHBox(heading("Security Status"), layout.NewSpacer(), widget.NewButtonWithIcon("Check Security", theme.ViewRefreshIcon(), loadSec)),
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

func (b *dashboard) systemToolsView(w *computerWindow) fyne.CanvasObject {
	// Sub-tab 1: Installed Applications
	appList := newRecordList([]string{"Application", "Version", "Publisher", "Location"}, "Click Refresh to load installed apps")
	appSearch := newSearch("Filter applications", func(q string) { appList.filter(q) })
	appStatus := widget.NewLabel("Ready")
	loadApps := func() {
		if !b.available(w.device, "sysmgmt") {
			return
		}
		appStatus.SetText("Loading applications…")
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "apps.list"})
			fyne.Do(func() {
				if err != nil {
					appStatus.SetText("Error: " + err.Error())
					return
				}
				var rows []record
				for i, a := range resp.Apps {
					rows = append(rows, record{key: fmt.Sprint(i), cells: []cell{value(a.Name), value(a.Version), value(a.Publisher), value(a.Location)}})
				}
				appList.set(rows)
				appStatus.SetText(fmt.Sprintf("%d installed applications", len(resp.Apps)))
			})
		}()
	}
	appsTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadApps), appSearch),
		appStatus, nil, nil, appList.Container,
	)

	// Sub-tab 2: Startup Manager
	startList := newRecordList([]string{"Name", "Scope", "Path / Command"}, "Click Refresh to load startup items")
	startSearch := newSearch("Filter startup items", func(q string) { startList.filter(q) })
	loadStartup := func() {
		if !b.available(w.device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "startup.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []record
				for i, s := range resp.StartupList {
					rows = append(rows, record{key: fmt.Sprint(i), cells: []cell{value(s.Name), value(s.Scope), value(s.Command)}})
				}
				startList.set(rows)
			})
		}()
	}
	startupTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadStartup), startSearch),
		nil, nil, nil, startList.Container,
	)

	// Sub-tab 3: Task Scheduler
	taskList := newRecordList([]string{"Task", "Status", "Schedule", "Command"}, "Click Refresh to load scheduled tasks")
	loadTasks := func() {
		if !b.available(w.device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "tasks.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []record
				for i, t := range resp.Tasks {
					rows = append(rows, record{key: fmt.Sprint(i), cells: []cell{value(t.Name), value(t.Status), value(t.Schedule), value(t.Command)}})
				}
				taskList.set(rows)
			})
		}()
	}
	tasksTab := container.NewBorder(
		container.NewHBox(heading("Scheduled Tasks"), layout.NewSpacer(), widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadTasks)),
		nil, nil, nil, taskList.Container,
	)

	// Sub-tab 4: Event Viewer
	logList := newRecordList([]string{"Time", "Level", "Source", "Message"}, "Click Refresh to load recent OS event logs")
	logSearch := newSearch("Filter event logs", func(q string) { logList.filter(q) })
	loadLogs := func() {
		if !b.available(w.device, "sysmgmt") {
			return
		}
		go func() {
			resp, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "logs.list"})
			fyne.Do(func() {
				if err != nil {
					return
				}
				var rows []record
				for i, l := range resp.Logs {
					rows = append(rows, record{key: fmt.Sprint(i), cells: []cell{value(l.Time), value(l.Level), value(l.Source), value(l.Message)}})
				}
				logList.set(rows)
			})
		}()
	}
	logsTab := container.NewBorder(
		container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), loadLogs), logSearch),
		nil, nil, nil, logList.Container,
	)

	// Sub-tab 5: Power Management
	pwrStatus := widget.NewLabel("Choose a power action for " + w.device.Host)
	powerBtn := func(label, action string, danger bool) *widget.Button {
		btn := widget.NewButton(label, func() {
			dialog.ShowConfirm("Power Management", fmt.Sprintf("Execute %s on %s?", label, w.device.Host), func(ok bool) {
				if !ok {
					return
				}
				pwrStatus.SetText("Sending " + action + "…")
				go func() {
					_, err := b.sysMgmtCall(w.device.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: action})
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
		widget.NewCard("Power Management, "+w.device.Host, "All power actions are audited and require confirmation.", container.NewVBox(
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
