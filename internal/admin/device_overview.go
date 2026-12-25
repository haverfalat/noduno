package admin

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *dashboard) overview(w *computerWindow, d protocol.Device) fyne.CanvasObject {
	r := d.Report
	if r == nil {
		r = &protocol.Report{}
	}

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
	if r.VM != nil && r.VM.Detected {
		vmLabel := "VM"
		if r.VM.Vendor != "" {
			vmLabel = "VM: " + r.VM.Vendor
		}
		chips.Add(statusChip(theme.StorageIcon(), vmLabel, color.NRGBA{R: 139, G: 92, B: 246, A: 50}))
	}
	if r.SessionHelper != nil {
		if r.SessionHelper.Connected {
			chips.Add(statusChip(theme.AccountIcon(), fmt.Sprintf("Helper: %s (Sess %d)", r.SessionHelper.Username, r.SessionHelper.SessionID), color.NRGBA{R: 46, G: 160, B: 67, A: 45}))
		} else {
			chips.Add(statusChip(theme.WarningIcon(), "Helper Disconnected", color.NRGBA{R: 230, G: 162, B: 60, A: 45}))
		}
	}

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
	btnLock := widget.NewButtonWithIcon("Restrictions / Lock", theme.WarningIcon(), func() { b.openLockDialog(w, d) })
	btnDemo := widget.NewButtonWithIcon("Cast Screen", theme.MediaPlayIcon(), func() { b.openDemoCastDialog(w, []protocol.Device{d}) })
	btnWebsites := widget.NewButtonWithIcon("Websites", theme.SearchIcon(), func() { b.showWebsitesFor(w, []protocol.Device{d}) })
	btnRestartAgent := widget.NewButtonWithIcon("Restart Agent", theme.ViewRefreshIcon(), func() { powerAction("Restart Agent", "agent.restart", "") })
	btnSleep := widget.NewButtonWithIcon("Sleep", theme.MediaPauseIcon(), func() { powerAction("Sleep", "power.action", "sleep") })
	btnReboot := widget.NewButtonWithIcon("Restart OS", theme.MediaReplayIcon(), func() { powerAction("Restart OS", "power.action", "restart") })
	btnShutdown := widget.NewButtonWithIcon("Shut Down", theme.MediaStopIcon(), func() { powerAction("Shut Down", "power.action", "shutdown") })
	btnShutdown.Importance = widget.DangerImportance

	if !d.Online {
		for _, btn := range []*widget.Button{
			btnSurv, btnScreen, btnTerm, btnFiles, btnCam, btnLock, btnDemo,
			btnWebsites, btnRestartAgent, btnSleep, btnReboot, btnShutdown,
		} {
			btn.Disable()
		}
	}

	actionCard := ui.PanelCard("Quick Actions", "", container.NewVBox(
		container.NewHBox(btnSurv, btnScreen, btnTerm, btnFiles, btnCam, btnAudio),
		container.NewHBox(btnLock, btnDemo, btnWebsites, btnRestartAgent, btnSleep, btnReboot, btnShutdown),
	))

	topSection := container.NewVBox(chips)
	if !d.Online {
		offlineMsg := "Device is offline. Showing last known data"
		if d.LastSeen != "" {
			offlineMsg += " from " + d.LastSeen + " UTC"
		}
		topSection.Add(statusChip(theme.WarningIcon(), offlineMsg+".", color.NRGBA{R: 235, G: 77, B: 75, A: 65}))
	}
	topSection.Add(actionCard)

	if r.Metrics != nil {
		m := r.Metrics
		tempSub := fmt.Sprintf("%d active processes", m.ActiveProcs)
		if m.TempC > 0 {
			tempSub = fmt.Sprintf("%.1f C | %s", m.TempC, tempSub)
		}
		memUsed := fmt.Sprintf("%.1f%% used", m.MemPct)
		if d.Memory > 0 && r.MemoryAvailable > 0 && d.Memory >= r.MemoryAvailable {
			memUsed = fmt.Sprintf("%s / %s", size(d.Memory-r.MemoryAvailable), size(d.Memory))
		}
		netSub := fmt.Sprintf("RX %s/s | TX %s/s", transferSize(m.NetRxBps), transferSize(m.NetTxBps))
		battText, battPct := "AC Power", 100.0
		if m.BatteryPct >= 0 {
			battPct = float64(m.BatteryPct)
			battText = fmt.Sprintf("%d%%", m.BatteryPct)
			if m.BatteryCharging {
				battText += " (AC)"
			}
		}
		topSection.Add(container.NewGridWithColumns(4,
			metricGaugeCard("CPU", theme.ComputerIcon(), m.CPUPct, fmt.Sprintf("%.1f%%", m.CPUPct), tempSub),
			metricGaugeCard("Memory", theme.StorageIcon(), m.MemPct, fmt.Sprintf("%.1f%%", m.MemPct), memUsed),
			metricGaugeCard("Disk", theme.FolderIcon(), m.DiskPct, fmt.Sprintf("%.1f%%", m.DiskPct), fmt.Sprintf("%d volume(s)", len(r.Volumes))),
			metricGaugeCard("Power / Net", theme.InfoIcon(), battPct, battText, netSub),
		))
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
	var vmStr, vmSignals string
	if r.VM != nil {
		if r.VM.Detected {
			if r.VM.Vendor != "" {
				vmStr = "Yes (" + r.VM.Vendor + ")"
			} else {
				vmStr = "Yes"
			}
		} else {
			vmStr = "No"
		}
		vmSignals = strings.Join(r.VM.Signals, ", ")
	}
	system := facts("System", "Platform", platform(d.OS), "Release", r.System, "Kernel", r.Kernel, "Architecture", d.Arch, "VM", vmStr, "VM signals", vmSignals, "Last boot", boot)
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
			"Screen Cast", castVal, "Internet", netVal, "Screen Lock", scrVal, "Input Lock", inpVal, "Monitor", monVal,
		))
	}
	if len(r.Graphics)+len(r.Displays) > 0 {
		right.Add(facts("Graphics", "GPU", strings.Join(r.Graphics, "\n"), "Displays", strings.Join(r.Displays, "\n")))
	}
	if len(ips) > 0 {
		right.Add(facts("Local network", "IPv4", strings.Join(ips, "\n")))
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
			"Execution Context", execCtx, "Session Helper", helperStr,
			"Desktop Access", desktopStr, "Logged-In Users", strings.Join(sessLines, "\n"),
		))
	}
	if d.Report == nil {
		right.Add(widget.NewLabel("Waiting for a detailed agent report."))
	}
	return container.NewVBox(topSection, container.NewGridWithColumns(2, container.NewVBox(system, hardware), right))
}
