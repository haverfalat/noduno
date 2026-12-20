package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/protocol"
)

func (b *dashboard) portForwardView(w *computerWindow) fyne.CanvasObject {
	if browserServer() != "" {
		return widget.NewLabel("Open Noduno Desktop to bind local TCP ports on this computer.")
	}
	if !b.available(w.device, protocol.PortForwardSession) {
		return widget.NewLabel("Port forwarding requires an online device with a current agent.")
	}
	u, err := url.Parse(b.api.Server)
	if err != nil || (u.Scheme != "https" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") {
		return widget.NewLabel("Connect to the Noduno API over HTTPS to forward TCP ports.")
	}

	deviceID := w.device.ID
	list := newRecordList([]string{"Name", "Local Listen", "Remote Target", "Status", "Activated For", "Updated (UTC)"}, "No port forward rules yet. Click Add Rule to create one.")
	status := widget.NewLabel("Create multiple per-device port forwards and activate them for this Admin, device groups, or specific computers.")
	status.Wrapping = fyne.TextWrapWord

	var mu sync.Mutex
	var rules []protocol.PortForwardRule
	activeStops := make(map[int64]func())
	boundAddrs := make(map[int64]string)

	stopRuleListener := func(ruleID int64) {
		mu.Lock()
		fn := activeStops[ruleID]
		delete(activeStops, ruleID)
		delete(boundAddrs, ruleID)
		mu.Unlock()
		if fn != nil {
			fn()
		}
	}

	stopAll := func() {
		mu.Lock()
		stops := make([]func(), 0, len(activeStops))
		for id, fn := range activeStops {
			stops = append(stops, fn)
			delete(activeStops, id)
			delete(boundAddrs, id)
		}
		mu.Unlock()
		for _, fn := range stops {
			fn()
		}
	}
	w.onClose = append(w.onClose, stopAll)

	var render func()
	render = func() {
		mu.Lock()
		rows := make([]record, 0, len(rules))
		for _, r := range rules {
			rule := r
			localStr := "Auto"
			if rule.LocalPort > 0 {
				localStr = fmt.Sprintf("127.0.0.1:%d", rule.LocalPort)
			}
			if addr, ok := boundAddrs[rule.ID]; ok {
				localStr = addr
			}
			stateCell := value("Stopped")
			if _, ok := activeStops[rule.ID]; ok {
				stateCell = cell{text: "Active (Listening)", importance: widget.SuccessImportance}
			} else if rule.Active {
				stateCell = cell{text: "Pending start", importance: widget.WarningImportance}
			}
			var targets []string
			if rule.ActivatedForAdmin {
				targets = append(targets, "Admin")
			}
			for _, g := range rule.ActivatedByGroups {
				targets = append(targets, "Group:"+g)
			}
			for _, did := range rule.ActivatedByDevices {
				label := fmt.Sprintf("PC#%d", did)
				for _, d := range b.data.Devices {
					if d.ID == did {
						label = d.Host
						break
					}
				}
				targets = append(targets, label)
			}
			actFor := "This Admin only"
			if len(targets) > 0 {
				actFor = strings.Join(targets, ", ")
			}
			rows = append(rows, record{
				key: strconv.FormatInt(rule.ID, 10),
				cells: []cell{
					value(rule.Name),
					value(localStr),
					value(fmt.Sprintf("%s:%d", rule.RemoteHost, rule.RemotePort)),
					stateCell,
					value(actFor),
					value(rule.UpdatedAt),
				},
			})
		}
		mu.Unlock()
		list.set(rows)
	}

	startRuleListener := func(rule protocol.PortForwardRule) error {
		mu.Lock()
		if _, exists := activeStops[rule.ID]; exists {
			mu.Unlock()
			return nil
		}
		mu.Unlock()

		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: rule.LocalPort})
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		mu.Lock()
		activeStops[rule.ID] = func() {
			cancel()
			_ = listener.Close()
		}
		boundAddrs[rule.ID] = listener.Addr().String()
		mu.Unlock()

		go func() {
			clients := make(chan struct{}, 16)
			for {
				conn, err := listener.AcceptTCP()
				if err != nil {
					return
				}
				select {
				case clients <- struct{}{}:
					go func() {
						defer func() { <-clients }()
						defer conn.Close()
						_ = b.forwardConnection(ctx, deviceID, rule.RemoteHost, uint16(rule.RemotePort), conn, func(detail string) {
							fyne.Do(func() {
								if ctx.Err() == nil {
									status.SetText(fmt.Sprintf("%s (%s -> %s:%d): %s", rule.Name, listener.Addr(), rule.RemoteHost, rule.RemotePort, detail))
								}
							})
						})
					}()
				default:
					_ = conn.Close()
				}
			}
		}()
		return nil
	}

	reload := func() {
		var loaded []protocol.PortForwardRule
		b.request("GET", fmt.Sprintf("/devices/%d/port-forwards", deviceID), nil, &loaded, func() {
			mu.Lock()
			rules = loaded
			present := make(map[int64]bool, len(loaded))
			for _, r := range loaded {
				present[r.ID] = true
			}
			var toStop []int64
			for id := range activeStops {
				if !present[id] {
					toStop = append(toStop, id)
				}
			}
			mu.Unlock()
			for _, id := range toStop {
				stopRuleListener(id)
			}
			for _, r := range loaded {
				if r.Active {
					if err := startRuleListener(r); err != nil {
						status.SetText(fmt.Sprintf("Rule %s failed to bind: %v", r.Name, err))
					}
				} else {
					stopRuleListener(r.ID)
				}
			}
			render()
		})
	}

	selectedRule := func() (protocol.PortForwardRule, bool) {
		sel := list.selection.selected(list.sourceKeys())
		if len(sel) == 0 {
			return protocol.PortForwardRule{}, false
		}
		id, _ := strconv.ParseInt(sel[0], 10, 64)
		mu.Lock()
		defer mu.Unlock()
		for _, r := range rules {
			if r.ID == id {
				return r, true
			}
		}
		return protocol.PortForwardRule{}, false
	}

	openEditor := func(existing *protocol.PortForwardRule) {
		nameE := widget.NewEntry()
		nameE.SetPlaceHolder("e.g. Web Console or RDP")
		localE := widget.NewEntry()
		localE.SetText("0")
		hostE := widget.NewEntry()
		hostE.SetText("127.0.0.1")
		portE := widget.NewEntry()
		portE.SetPlaceHolder("8080")
		activeChk := widget.NewCheck("Activate immediately", nil)
		activeChk.SetChecked(true)
		adminChk := widget.NewCheck("Activate on this Admin (Local)", nil)
		adminChk.SetChecked(true)

		selectedGroups := map[string]bool{}
		selectedDevs := map[int64]bool{}

		title := "Add Port Forward Rule"
		var ruleID int64
		if existing != nil {
			title = "Edit Port Forward Rule"
			ruleID = existing.ID
			nameE.SetText(existing.Name)
			localE.SetText(strconv.Itoa(existing.LocalPort))
			hostE.SetText(existing.RemoteHost)
			portE.SetText(strconv.Itoa(existing.RemotePort))
			activeChk.SetChecked(existing.Active)
			adminChk.SetChecked(existing.ActivatedForAdmin)
			for _, g := range existing.ActivatedByGroups {
				selectedGroups[g] = true
			}
			for _, id := range existing.ActivatedByDevices {
				selectedDevs[id] = true
			}
		}

		groupChecks := container.NewVBox()
		for _, grp := range b.data.Groups {
			gName := grp.Name
			chk := widget.NewCheck(gName, func(on bool) {
				selectedGroups[gName] = on
			})
			chk.SetChecked(selectedGroups[gName])
			groupChecks.Add(chk)
		}
		if len(groupChecks.Objects) == 0 {
			groupChecks.Add(widget.NewLabel("No device groups available."))
		}

		devChecks := container.NewVBox()
		for _, dev := range b.data.Devices {
			if dev.ID == deviceID {
				continue
			}
			d := dev
			chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s)", d.Host, d.Group, platform(d.OS)), func(on bool) {
				selectedDevs[d.ID] = on
			})
			chk.SetChecked(selectedDevs[d.ID])
			devChecks.Add(chk)
		}
		if len(devChecks.Objects) == 0 {
			devChecks.Add(widget.NewLabel("No other devices enrolled yet."))
		}

		scopeBox := container.NewVBox(
			widget.NewLabel("Device Groups"),
			groupChecks,
			widget.NewSeparator(),
			widget.NewLabel("Specific Computers"),
			devChecks,
		)
		scopeScroll := container.NewVScroll(scopeBox)
		scopeScroll.SetMinSize(fyne.NewSize(380, 170))

		items := []*widget.FormItem{
			widget.NewFormItem("Name", nameE),
			widget.NewFormItem("Local port (0 = auto)", localE),
			widget.NewFormItem("Remote host", hostE),
			widget.NewFormItem("Remote port", portE),
			widget.NewFormItem("", activeChk),
			widget.NewFormItem("", adminChk),
			widget.NewFormItem("Activate for", scopeScroll),
		}
		dialog.ShowForm(title, "Save", "Cancel", items, func(ok bool) {
			if !ok {
				return
			}
			lp, err := strconv.Atoi(strings.TrimSpace(localE.Text))
			if err != nil || lp < 0 || lp > 65535 {
				dialog.ShowError(fmt.Errorf("local port must be 0..65535"), w)
				return
			}
			rp, err := strconv.Atoi(strings.TrimSpace(portE.Text))
			if err != nil || rp < 1 || rp > 65535 {
				dialog.ShowError(fmt.Errorf("remote port must be 1..65535"), w)
				return
			}
			var actGroups []string
			for g, on := range selectedGroups {
				if on {
					actGroups = append(actGroups, g)
				}
			}
			var actIDs []int64
			for id, on := range selectedDevs {
				if on {
					actIDs = append(actIDs, id)
				}
			}
			payload := protocol.PortForwardRule{
				ID:                 ruleID,
				Name:               strings.TrimSpace(nameE.Text),
				LocalPort:          lp,
				RemoteHost:         strings.TrimSpace(hostE.Text),
				RemotePort:         rp,
				Active:             activeChk.Checked,
				ActivatedForAdmin:  adminChk.Checked,
				ActivatedByGroups:  actGroups,
				ActivatedByDevices: actIDs,
			}
			var saved protocol.PortForwardRule
			b.request("POST", fmt.Sprintf("/devices/%d/port-forwards", deviceID), payload, &saved, func() {
				stopRuleListener(saved.ID)
				status.SetText("Saved rule " + saved.Name)
				reload()
			})
		}, w)
	}

	toggleActive := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select rule", "Select a port forward rule first.", w)
			return
		}
		r.Active = !r.Active
		var saved protocol.PortForwardRule
		b.request("POST", fmt.Sprintf("/devices/%d/port-forwards", deviceID), r, &saved, func() {
			if !saved.Active {
				stopRuleListener(saved.ID)
				status.SetText("Stopped " + saved.Name)
			} else {
				status.SetText("Activated " + saved.Name)
			}
			reload()
		})
	}

	deleteRule := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select rule", "Select a port forward rule first.", w)
			return
		}
		dialog.ShowConfirm("Delete Port Forward", "Delete rule \""+r.Name+"\"?", func(yes bool) {
			if !yes {
				return
			}
			b.request("DELETE", fmt.Sprintf("/devices/%d/port-forwards/%d", deviceID, r.ID), nil, nil, func() {
				stopRuleListener(r.ID)
				status.SetText("Deleted " + r.Name)
				reload()
			})
		}, w)
	}

	list.menu = func() []*fyne.MenuItem {
		r, ok := selectedRule()
		if !ok {
			return nil
		}
		actLabel := "Activate"
		if r.Active {
			actLabel = "Deactivate"
		}
		return []*fyne.MenuItem{
			fyne.NewMenuItem(actLabel, toggleActive),
			fyne.NewMenuItem("Edit", func() { openEditor(&r) }),
			fyne.NewMenuItem("Delete", deleteRule),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Refresh", reload),
		}
	}

	addBtn := primary("Add Rule", theme.ContentAddIcon(), func() { openEditor(nil) })
	editBtn := widget.NewButtonWithIcon("Edit", theme.DocumentCreateIcon(), func() {
		if r, ok := selectedRule(); ok {
			openEditor(&r)
		}
	})
	toggleBtn := widget.NewButtonWithIcon("Activate / Stop", theme.MediaPlayIcon(), toggleActive)
	delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), deleteRule)
	delBtn.Importance = widget.DangerImportance
	refBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), reload)

	bar := container.NewHScroll(container.NewHBox(addBtn, editBtn, toggleBtn, delBtn, layout.NewSpacer(), refBtn))
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}

func (b *dashboard) forwardConnection(ctx context.Context, deviceID int64, host string, port uint16, conn *net.TCPConn, status func(string)) error {
	stream, err := b.api.OpenSession(deviceID, protocol.PortForwardSession)
	if err != nil {
		return err
	}
	defer stream.Close()
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	defer stop()
	stream.SetReadLimit(64 << 10)
	if err := stream.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "open", Host: host, Port: port}, 10*time.Second); err != nil {
		return err
	}
	_ = stream.SetReadDeadline(time.Now().Add(40 * time.Second))
	var response protocol.PortForwardFrame
	if err := stream.ReadJSON(&response); err != nil {
		return err
	}
	_ = stream.SetReadDeadline(time.Time{})
	if response.Kind != "ready" {
		return fmt.Errorf("device connection failed: %s", response.Error)
	}
	status("Connected.")
	return stream.RelayTCP(ctx, conn)
}
