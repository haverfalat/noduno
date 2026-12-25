package network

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
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func (b *Handler) PortForwardView(w state.DeviceContext) fyne.CanvasObject {
	if adminplatform.BrowserServer() != "" {
		return widget.NewLabel("Open Noduno Desktop to bind local TCP ports on this computer.")
	}
	if !b.Available(w.Device, protocol.PortForwardSession) {
		return widget.NewLabel("Port forwarding requires an online device with a current agent.")
	}
	u, err := url.Parse(b.API.Server)
	if err != nil || (u.Scheme != "https" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") {
		return widget.NewLabel("Connect to the Noduno API over HTTPS to forward TCP ports.")
	}

	deviceID := w.Device.ID
	list := ui.NewRecordList([]string{"Name", "Local Listen", "Remote Target", "Status", "Activated For", "Updated (UTC)"}, "No port forward rules yet. Click Add Rule to create one.")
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
	w.AddOnClose(stopAll)

	var render func()
	render = func() {
		mu.Lock()
		rows := make([]ui.Record, 0, len(rules))
		for _, r := range rules {
			rule := r
			localStr := "Auto"
			if rule.LocalPort > 0 {
				localStr = fmt.Sprintf("127.0.0.1:%d", rule.LocalPort)
			}
			if addr, ok := boundAddrs[rule.ID]; ok {
				localStr = addr
			}
			stateCell := ui.Value("Stopped")
			if _, ok := activeStops[rule.ID]; ok {
				stateCell = ui.Cell{Text: "Active (Listening)", Importance: widget.SuccessImportance}
			} else if rule.Active {
				stateCell = ui.Cell{Text: "Pending start", Importance: widget.WarningImportance}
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
				for _, d := range b.Data().Devices {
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
			rows = append(rows, ui.Record{
				Key: strconv.FormatInt(rule.ID, 10),
				Cells: []ui.Cell{
					ui.Value(rule.Name),
					ui.Value(localStr),
					ui.Value(fmt.Sprintf("%s:%d", rule.RemoteHost, rule.RemotePort)),
					stateCell,
					ui.Value(actFor),
					ui.Value(rule.UpdatedAt),
				},
			})
		}
		mu.Unlock()
		list.Set(rows)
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
		b.Request("GET", fmt.Sprintf("/devices/%d/port-forwards", deviceID), nil, &loaded, func() {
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
		sel := list.Selection.Selected(list.SourceKeys())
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
		b.openPortForwardEditor(w, existing, status, reload, stopRuleListener)
	}

	toggleActive := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select rule", "Select a port forward rule first.", w)
			return
		}
		r.Active = !r.Active
		var saved protocol.PortForwardRule
		b.Request("POST", fmt.Sprintf("/devices/%d/port-forwards", deviceID), r, &saved, func() {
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
			b.Request("DELETE", fmt.Sprintf("/devices/%d/port-forwards/%d", deviceID, r.ID), nil, nil, func() {
				stopRuleListener(r.ID)
				status.SetText("Deleted " + r.Name)
				reload()
			})
		}, w)
	}

	list.Menu = func() []*fyne.MenuItem {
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

	addBtn := ui.Primary("Add Rule", theme.ContentAddIcon(), func() { openEditor(nil) })
	editBtn := widget.NewButtonWithIcon("Edit", theme.DocumentCreateIcon(), func() {
		if r, ok := selectedRule(); ok {
			openEditor(&r)
		}
	})
	toggleBtn := widget.NewButtonWithIcon("Activate / Stop", theme.MediaPlayIcon(), toggleActive)
	delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), deleteRule)
	delBtn.Importance = widget.DangerImportance
	refBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), reload)

	bar := container.NewBorder(nil, nil, container.NewHBox(addBtn, editBtn, toggleBtn, delBtn), refBtn, nil)
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}

func (b *Handler) forwardConnection(ctx context.Context, deviceID int64, host string, port uint16, conn *net.TCPConn, status func(string)) error {
	stream, err := b.API.OpenSession(deviceID, protocol.PortForwardSession)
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
