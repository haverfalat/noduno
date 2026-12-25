package admin

import (
	"fmt"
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

type deviceInspector struct {
	b        *dashboard
	devID    int64
	lastCPU  float64
	lastMem  float64
	lastDisk float64
	root     *fyne.Container
	scroll   *container.Scroll
	content  *fyne.Container
}

func (b *dashboard) newDeviceInspector() *deviceInspector {
	ins := &deviceInspector{
		b:       b,
		content: container.NewVBox(),
	}
	ins.scroll = container.NewVScroll(container.New(layout.NewCustomPaddedLayout(10, 10, 10, 10), ins.content))
	panel := ui.NewSurface(ui.ColorNameSurface, "", 0, 0, 0, 0, ins.scroll)
	ins.root = container.NewBorder(nil, nil, widget.NewSeparator(), nil, panel)
	ins.setDevice(nil)
	return ins
}

func (ins *deviceInspector) setDevice(d *protocol.Device) {
	if d == nil {
		ins.devID = 0
		empty := container.NewCenter(
			container.NewVBox(
				widget.NewLabelWithStyle("No device selected", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
				ui.MutedLabel("Select a computer from the list or grid\nto view telemetry and launch tools."),
			),
		)
		ins.content.Objects = []fyne.CanvasObject{empty}
		ins.content.Refresh()
		return
	}

	dev := *d
	sameDevice := ins.devID == dev.ID
	prevCPU, prevMem, prevDisk := 0.0, 0.0, 0.0
	if sameDevice {
		prevCPU, prevMem, prevDisk = ins.lastCPU, ins.lastMem, ins.lastDisk
	}
	ins.devID = dev.ID
	b := ins.b

	title := widget.NewLabelWithStyle(dev.Host, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.Truncation = fyne.TextTruncateEllipsis

	statusText := "Offline"
	statusImp := widget.DangerImportance
	if dev.Online {
		st := deviceStateCell(dev)
		if st.Text != "" && st.Text != "Normal" && st.Text != "-" {
			statusText = st.Text
			statusImp = st.Importance
		} else {
			statusText = "Online"
			statusImp = widget.SuccessImportance
		}
	}
	statusLbl := widget.NewLabel(statusText)
	statusLbl.Importance = statusImp

	var metaParts []string
	if p := b.devicePlatform(dev); p != "" {
		metaParts = append(metaParts, p)
	}
	if dev.Arch != "" {
		metaParts = append(metaParts, dev.Arch)
	}
	if dev.Version != "" {
		metaParts = append(metaParts, "v"+dev.Version)
	}
	subLbl := ui.MutedLabel(strings.Join(metaParts, ", "))
	subLbl.Truncation = fyne.TextTruncateEllipsis

	header := container.NewVBox(
		container.NewBorder(nil, nil, nil, statusLbl, title),
		subLbl,
	)

	openTab := func(tabName string) {
		b.selectDevice(dev.ID)
		b.deviceDetails(dev)
		if cw := b.details[dev.ID]; cw != nil && cw.tabs != nil {
			for idx, item := range cw.tabs.Items {
				if item.Text == tabName {
					cw.tabs.SelectIndex(idx)
					break
				}
			}
		}
	}

	btnScreen := widget.NewButtonWithIcon("Remote Desktop", theme.ComputerIcon(), func() {
		b.selectDevice(dev.ID)
		b.deviceDetails(dev)
		if cw := b.details[dev.ID]; cw != nil && cw.screen != nil {
			cw.screen.start()
		}
	})
	btnScreen.Importance = widget.HighImportance
	if !b.available(dev, "screen") {
		btnScreen.Disable()
	}

	btnSurv := widget.NewButtonWithIcon("Surveillance", theme.VisibilityIcon(), func() { openTab("Surveillance") })
	if !dev.Online {
		btnSurv.Disable()
	}

	btnTerm := widget.NewButtonWithIcon("Terminal", theme.DocumentCreateIcon(), func() {
		b.selectDevice(dev.ID)
		b.deviceDetails(dev)
		b.openTerminal(b.details[dev.ID])
	})
	if !b.available(dev, "terminal") {
		btnTerm.Disable()
	}

	btnFiles := widget.NewButtonWithIcon("Files", theme.FolderOpenIcon(), func() {
		b.selectDevice(dev.ID)
		b.deviceDetails(dev)
		b.openFiles(b.details[dev.ID])
	})
	if !b.available(dev, "files") {
		btnFiles.Disable()
	}

	btnCam := widget.NewButtonWithIcon("Camera", theme.MediaVideoIcon(), func() {
		b.selectDevice(dev.ID)
		b.deviceDetails(dev)
		if cw := b.details[dev.ID]; cw != nil && cw.camera != nil {
			cw.camera.start()
		}
	})
	if !b.available(dev, "camera") {
		btnCam.Disable()
	}

	btnAudio := widget.NewButtonWithIcon("Audio", theme.VolumeUpIcon(), func() { openTab("Audio") })
	if !b.available(dev, "audio") {
		btnAudio.Disable()
	}

	btnLock := widget.NewButtonWithIcon("Restrictions", theme.WarningIcon(), func() {
		b.openLockDialog(b.Window, dev)
	})
	if !b.available(dev, "sysmgmt") {
		btnLock.Disable()
	}

	btnCast := widget.NewButtonWithIcon("Cast Screen", theme.MediaPlayIcon(), func() {
		b.openDemoCastDialog(b.Window, []protocol.Device{dev})
	})
	if !b.available(dev, "sysmgmt") {
		btnCast.Disable()
	}

	btnProcs := widget.NewButtonWithIcon("Processes", theme.ListIcon(), func() { openTab("Processes") })
	btnSvcs := widget.NewButtonWithIcon("Services", theme.CheckButtonCheckedIcon(), func() { openTab("Services") })
	btnPopup := widget.NewButtonWithIcon("Send Popup", theme.MailSendIcon(), func() { openTab("Popups") })
	btnRestart := widget.NewButtonWithIcon("Restart Agent", theme.ViewRefreshIcon(), func() {
		dialog.ShowConfirm("Restart Agent", "Restart the Noduno agent service on "+dev.Host+"?", func(yes bool) {
			if !yes {
				return
			}
			go func() {
				_, _ = b.sysMgmtCall(dev.ID, protocol.SysMgmtFrame{Op: "agent.restart"})
			}()
		}, b.Window)
	})
	if !b.available(dev, "sysmgmt") {
		btnProcs.Disable()
		btnSvcs.Disable()
		btnPopup.Disable()
		btnRestart.Disable()
	}

	btnMore := widget.NewButtonWithIcon("More…", theme.NavigateNextIcon(), func() {
		b.deviceDetails(dev)
	})
	btnMore.Importance = widget.HighImportance

	actions := container.NewVBox(
		btnScreen,
		container.NewGridWithColumns(2, btnTerm, btnFiles),
		container.NewGridWithColumns(2, btnCam, btnAudio),
		container.NewGridWithColumns(2, btnSurv, btnCast),
		container.NewGridWithColumns(2, btnLock, btnPopup),
		container.NewGridWithColumns(2, btnProcs, btnSvcs),
		btnRestart,
		btnMore,
	)

	items := []fyne.CanvasObject{
		header,
		widget.NewSeparator(),
		actions,
	}

	if dev.Report != nil && dev.Report.Metrics != nil {
		m := dev.Report.Metrics
		ins.lastCPU, ins.lastMem, ins.lastDisk = m.CPUPct, m.MemPct, m.DiskPct
		barPad := theme.Padding()
		metricRow := func(label string, fromPct, pct float64) fyne.CanvasObject {
			lbl := ui.MutedLabel(label)
			val := widget.NewLabelWithStyle(fmt.Sprintf("%.0f%%", pct), fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
			bar := container.New(layout.NewCustomPaddedLayout(0, 2, barPad, barPad),
				ui.VisualBarFrom(fromPct, pct, ui.MeterColor(pct)),
			)
			return container.NewVBox(
				container.NewBorder(nil, nil, lbl, val),
				bar,
			)
		}
		metricsBlock := container.New(layout.NewCustomPaddedLayout(0, 6, 0, 0),
			container.NewVBox(
				widget.NewLabelWithStyle("Resources", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				metricRow("CPU", prevCPU, m.CPUPct),
				metricRow("Memory", prevMem, m.MemPct),
				metricRow("Disk", prevDisk, m.DiskPct),
			),
		)
		items = append(items,
			widget.NewSeparator(),
			metricsBlock,
		)
	}

	kv := func(k, v string) fyne.CanvasObject {
		if strings.TrimSpace(v) == "" {
			v = "-"
		}
		val := widget.NewLabel(v)
		val.Alignment = fyne.TextAlignTrailing
		val.Truncation = fyne.TextTruncateEllipsis
		return container.NewBorder(nil, nil, ui.MutedLabel(k), nil, val)
	}

	ipText := dev.IP
	if dev.Report != nil {
		var ips []string
		for _, iface := range dev.Report.Interfaces {
			for _, addr := range iface.Addresses {
				if !strings.Contains(addr, ":") {
					ips = append(ips, addr)
				}
			}
		}
		if len(ips) > 0 {
			ipText = strings.Join(ips, ", ")
		}
	}

	vmText := "-"
	if dev.Report != nil && dev.Report.VM != nil {
		if dev.Report.VM.Detected {
			if dev.Report.VM.Vendor != "" {
				vmText = "Yes (" + dev.Report.VM.Vendor + ")"
			} else {
				vmText = "Yes"
			}
		} else {
			vmText = "No"
		}
	}

	items = append(items,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Details", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		kv("User", dev.Username),
		kv("Group", dev.Group),
		kv("IP", ipText),
		kv("VM", vmText),
		kv("Last seen", dev.LastSeen),
	)

	ins.content.Objects = items
	ins.content.Refresh()
}

func (b *dashboard) syncInspector() {
	if b.inspector == nil {
		return
	}
	if dev, ok := b.selected(); ok {
		b.inspector.setDevice(&dev)
		return
	}
	b.inspector.setDevice(nil)
}
