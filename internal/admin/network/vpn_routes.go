package network

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"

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

func (b *Handler) VPNRoutesView(w state.DeviceContext) fyne.CanvasObject {
	if !b.Available(w.Device, protocol.VPNRoutesSession) {
		return widget.NewLabel("VPN routes require an online device with a current agent.")
	}
	scope := state.NewScope()
	w.AddOnClose(scope.Close)
	deviceID := w.Device.ID

	list := ui.NewRecordList([]string{"Name", "Subnet CIDR", "Status", "Activated For", "Updated (UTC)"}, "No VPN routes defined for this device. Click Add Route to create one (e.g. 10.0.0.0/16).")
	status := widget.NewLabel("Per-device subnet CIDRs (e.g. 10.0.0.0/16). Activate for Local Admin, Groups, or Devices, or start a local Reverse Proxy.")
	status.Wrapping = fyne.TextWrapWord

	var mu sync.Mutex
	var rules []protocol.VPNRouteRule
	tunnelStops := make(map[int64]func())
	var proxyStop func()
	var proxyAddr string

	stopAllTunnels := func() {
		mu.Lock()
		stops := make([]func(), 0, len(tunnelStops))
		for id, fn := range tunnelStops {
			stops = append(stops, fn)
			delete(tunnelStops, id)
		}
		ps := proxyStop
		proxyStop = nil
		proxyAddr = ""
		mu.Unlock()
		if ps != nil {
			ps()
		}
		for _, fn := range stops {
			fn()
		}
	}
	scope.Add(stopAllTunnels)

	deviceName := func(id int64) string {
		for _, d := range b.Data().Devices {
			if d.ID == id {
				return d.Host
			}
		}
		return fmt.Sprintf("#%d", id)
	}

	render := func() {
		mu.Lock()
		rows := make([]ui.Record, 0, len(rules))
		for _, r := range rules {
			stateCell := ui.Value("Inactive")
			if r.Active {
				stateCell = ui.Cell{Text: "Active", Importance: widget.SuccessImportance}
			}
			var targets []string
			if r.ActivatedForAdmin {
				targets = append(targets, "Local Admin")
			}
			if len(r.ActivatedByGroups) > 0 {
				targets = append(targets, "Groups: "+strings.Join(r.ActivatedByGroups, ", "))
			}
			if len(r.ActivatedByDevices) > 0 {
				var devNames []string
				for _, id := range r.ActivatedByDevices {
					devNames = append(devNames, deviceName(id))
				}
				targets = append(targets, "Devices: "+strings.Join(devNames, ", "))
			}
			actText := "None"
			if len(targets) > 0 {
				actText = strings.Join(targets, " · ")
			}
			rows = append(rows, ui.Record{
				Key: strconv.FormatInt(r.ID, 10),
				Cells: []ui.Cell{
					ui.Value(r.Name),
					ui.Value(r.CIDR),
					stateCell,
					ui.Value(actText),
					ui.Value(r.UpdatedAt),
				},
			})
		}
		mu.Unlock()
		list.Set(rows)
	}

	reload := func() {
		var loaded []protocol.VPNRouteRule
		b.Request("GET", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), nil, &loaded, func() {
			mu.Lock()
			rules = loaded
			mu.Unlock()
			render()
		})
	}

	selectedRule := func() (protocol.VPNRouteRule, bool) {
		sel := list.Selection.Selected(list.SourceKeys())
		if len(sel) == 0 {
			return protocol.VPNRouteRule{}, false
		}
		id, _ := strconv.ParseInt(sel[0], 10, 64)
		mu.Lock()
		defer mu.Unlock()
		for _, r := range rules {
			if r.ID == id {
				return r, true
			}
		}
		return protocol.VPNRouteRule{}, false
	}

	openEditor := func(existing *protocol.VPNRouteRule) {
		b.openVPNRouteEditor(w, existing, status, reload)
	}

	toggleActive := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select route", "Select a VPN route first.", w)
			return
		}
		r.Active = !r.Active
		var saved protocol.VPNRouteRule
		b.Request("POST", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), r, &saved, func() {
			if saved.Active {
				status.SetText("Activated route " + saved.CIDR)
			} else {
				status.SetText("Deactivated route " + saved.CIDR)
			}
			reload()
		})
	}

	deleteRule := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select route", "Select a VPN route first.", w)
			return
		}
		dialog.ShowConfirm("Delete VPN Route", "Delete route \""+r.Name+" ("+r.CIDR+")\"?", func(yes bool) {
			if !yes {
				return
			}
			b.Request("DELETE", fmt.Sprintf("/devices/%d/vpn-routes/%d", deviceID, r.ID), nil, nil, func() {
				status.SetText("Deleted route " + r.CIDR)
				reload()
			})
		}, w)
	}

	tunnelViaRoute := func() {
		b.openVPNTunnel(w, selectedRule, func(id int64, stop func()) {
			mu.Lock()
			if prev := tunnelStops[id]; prev != nil {
				prev()
			}
			tunnelStops[id] = stop
			mu.Unlock()
		}, status)
	}

	var proxyBtn *widget.Button
	toggleReverseProxy := func() {
		if adminplatform.BrowserServer() != "" {
			dialog.ShowInformation("Desktop required", "The local SOCKS5/HTTP Reverse Proxy runs in Noduno Desktop.", w)
			return
		}
		mu.Lock()
		running := proxyStop != nil
		if running {
			ps := proxyStop
			proxyStop = nil
			proxyAddr = ""
			mu.Unlock()
			ps()
			proxyBtn.SetText("Start SOCKS5/HTTP Proxy")
			status.SetText("Local SOCKS5/HTTP Proxy stopped.")
			return
		}
		mu.Unlock()

		portE := widget.NewEntry()
		portE.SetText("1080")
		dialog.ShowForm("Start Local Reverse Proxy (SOCKS5 + HTTP)", "Start", "Cancel", []*widget.FormItem{
			widget.NewFormItem("Local port (0 = auto)", portE),
		}, func(ok bool) {
			if !ok {
				return
			}
			lp, err := strconv.Atoi(strings.TrimSpace(portE.Text))
			if err != nil || lp < 0 || lp > 65535 {
				dialog.ShowError(fmt.Errorf("port must be 0..65535"), w)
				return
			}
			ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: lp})
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			mu.Lock()
			proxyStop = func() {
				cancel()
				_ = ln.Close()
			}
			proxyAddr = ln.Addr().String()
			mu.Unlock()

			proxyBtn.SetText("Stop Proxy (" + proxyAddr + ")")
			status.SetText(fmt.Sprintf("Reverse Proxy listening on %s (SOCKS5 & HTTP CONNECT) for active routes on %s", proxyAddr, w.Device.Host))

			routeAllows := func(host string) bool {
				addr, err := netip.ParseAddr(host)
				if err != nil {
					return false
				}
				mu.Lock()
				defer mu.Unlock()
				for _, r := range rules {
					if !r.Active {
						continue
					}
					if p, err := netip.ParsePrefix(r.CIDR); err == nil && p.Contains(addr) {
						return true
					}
				}
				return false
			}

			go func() {
				for {
					conn, err := ln.AcceptTCP()
					if err != nil {
						return
					}
					go b.handleVPNProxyConn(ctx, deviceID, conn, routeAllows)
				}
			}()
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
			fyne.NewMenuItem("Tunnel IP in CIDR", tunnelViaRoute),
			fyne.NewMenuItem("Delete", deleteRule),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Refresh", reload),
		}
	}

	addBtn := ui.Primary("Add Route", theme.ContentAddIcon(), func() { openEditor(nil) })
	editBtn := widget.NewButtonWithIcon("Edit", theme.DocumentCreateIcon(), func() {
		if r, ok := selectedRule(); ok {
			openEditor(&r)
		}
	})
	toggleBtn := widget.NewButtonWithIcon("Toggle", theme.MediaPlayIcon(), toggleActive)
	tunnelBtn := widget.NewButtonWithIcon("Tunnel", theme.ComputerIcon(), tunnelViaRoute)
	proxyBtn = widget.NewButtonWithIcon("Reverse Proxy", theme.SettingsIcon(), toggleReverseProxy)
	delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), deleteRule)
	delBtn.Importance = widget.DangerImportance
	refBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), reload)

	leftTools := container.NewHScroll(container.NewHBox(addBtn, editBtn, toggleBtn, tunnelBtn, proxyBtn, delBtn))
	bar := container.NewBorder(nil, nil, nil, refBtn, leftTools)
	reload()
	return container.NewPadded(container.NewBorder(bar, status, nil, nil, list.Container))
}
