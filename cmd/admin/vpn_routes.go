package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

func (b *dashboard) vpnRoutesView(w *computerWindow) fyne.CanvasObject {
	if !b.available(w.device, protocol.VPNRoutesSession) {
		return widget.NewLabel("VPN routes require an online device with a current agent.")
	}
	scope := newScope()
	w.onClose = append(w.onClose, scope.close)
	deviceID := w.device.ID

	list := newRecordList([]string{"Name", "Subnet CIDR", "Status", "Activated For", "Updated (UTC)"}, "No VPN routes defined for this device. Click Add Route to create one (e.g. 10.0.0.0/16).")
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
	scope.add(stopAllTunnels)

	deviceName := func(id int64) string {
		for _, d := range b.data.Devices {
			if d.ID == id {
				return d.Host
			}
		}
		return fmt.Sprintf("#%d", id)
	}

	render := func() {
		mu.Lock()
		rows := make([]record, 0, len(rules))
		for _, r := range rules {
			stateCell := value("Inactive")
			if r.Active {
				stateCell = cell{text: "Active", importance: widget.SuccessImportance}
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
			rows = append(rows, record{
				key: strconv.FormatInt(r.ID, 10),
				cells: []cell{
					value(r.Name),
					value(r.CIDR),
					stateCell,
					value(actText),
					value(r.UpdatedAt),
				},
			})
		}
		mu.Unlock()
		list.set(rows)
	}

	reload := func() {
		var loaded []protocol.VPNRouteRule
		b.request("GET", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), nil, &loaded, func() {
			mu.Lock()
			rules = loaded
			mu.Unlock()
			render()
		})
	}

	selectedRule := func() (protocol.VPNRouteRule, bool) {
		sel := list.selection.selected(list.sourceKeys())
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
		nameE := widget.NewEntry()
		nameE.SetPlaceHolder("e.g. Lab / Campus Subnet")
		cidrE := widget.NewEntry()
		cidrE.SetPlaceHolder("10.0.0.0/16")
		activeChk := widget.NewCheck("Route active", nil)
		activeChk.SetChecked(true)
		adminChk := widget.NewCheck("Activate for local Admin machine (where Admin is open)", nil)

		selectedGroups := make(map[string]bool)
		selectedDevs := make(map[int64]bool)
		var ruleID int64
		title := "Add VPN Route"
		if existing != nil {
			title = "Edit VPN Route"
			ruleID = existing.ID
			nameE.SetText(existing.Name)
			cidrE.SetText(existing.CIDR)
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
			if gName == "" {
				continue
			}
			chk := widget.NewCheck("Group: "+gName, func(v bool) {
				if v {
					selectedGroups[gName] = true
				} else {
					delete(selectedGroups, gName)
				}
			})
			chk.SetChecked(selectedGroups[gName])
			groupChecks.Add(chk)
		}
		if len(groupChecks.Objects) == 0 {
			groupChecks.Add(widget.NewLabel("No device groups defined."))
		}

		devChecks := container.NewVBox()
		for _, dev := range b.data.Devices {
			if dev.ID == deviceID {
				continue
			}
			d := dev
			chk := widget.NewCheck(fmt.Sprintf("%s (%s · %s)", d.Host, platform(d.OS), d.Group), func(v bool) {
				if v {
					selectedDevs[d.ID] = true
				} else {
					delete(selectedDevs, d.ID)
				}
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
		scopeScroll.SetMinSize(fyne.NewSize(260, 190))

		items := []*widget.FormItem{
			widget.NewFormItem("Route name", nameE),
			widget.NewFormItem("Subnet CIDR", cidrE),
			widget.NewFormItem("", activeChk),
			widget.NewFormItem("", adminChk),
			widget.NewFormItem("Activate for", scopeScroll),
		}
		dialog.ShowForm(title, "Save", "Cancel", items, func(ok bool) {
			if !ok {
				return
			}
			cidr, err := protocol.ValidateCIDR(strings.TrimSpace(cidrE.Text))
			if err != nil {
				dialog.ShowError(err, w)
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
			payload := protocol.VPNRouteRule{
				ID:                 ruleID,
				Name:               strings.TrimSpace(nameE.Text),
				CIDR:               cidr,
				Active:             activeChk.Checked,
				ActivatedForAdmin:  adminChk.Checked,
				ActivatedByGroups:  actGroups,
				ActivatedByDevices: actIDs,
			}
			var saved protocol.VPNRouteRule
			b.request("POST", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), payload, &saved, func() {
				status.SetText("Saved VPN route " + saved.CIDR)
				reload()
			})
		}, w)
	}

	toggleActive := func() {
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select route", "Select a VPN route first.", w)
			return
		}
		r.Active = !r.Active
		var saved protocol.VPNRouteRule
		b.request("POST", fmt.Sprintf("/devices/%d/vpn-routes", deviceID), r, &saved, func() {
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
			b.request("DELETE", fmt.Sprintf("/devices/%d/vpn-routes/%d", deviceID, r.ID), nil, nil, func() {
				status.SetText("Deleted route " + r.CIDR)
				reload()
			})
		}, w)
	}

	tunnelViaRoute := func() {
		if browserServer() != "" {
			dialog.ShowInformation("Desktop required", "Local TCP tunneling is available in Noduno Desktop.", w)
			return
		}
		r, ok := selectedRule()
		if !ok {
			dialog.ShowInformation("Select route", "Select a VPN route first.", w)
			return
		}
		if !r.Active {
			dialog.ShowInformation("Route inactive", "Activate this VPN route before tunneling through it.", w)
			return
		}
		prefix, err := netip.ParsePrefix(r.CIDR)
		if err != nil {
			return
		}
		ipE := widget.NewEntry()
		ipE.SetPlaceHolder(prefix.Addr().Next().String())
		portE := widget.NewEntry()
		portE.SetPlaceHolder("80")
		localE := widget.NewEntry()
		localE.SetText("0")

		items := []*widget.FormItem{
			widget.NewFormItem("Target IP in "+r.CIDR, ipE),
			widget.NewFormItem("Target port", portE),
			widget.NewFormItem("Local bind port (0=auto)", localE),
		}
		dialog.ShowForm("Tunnel / Probe via "+r.CIDR, "Connect", "Cancel", items, func(ok bool) {
			if !ok {
				return
			}
			addr, err := netip.ParseAddr(strings.TrimSpace(ipE.Text))
			if err != nil || !prefix.Contains(addr) {
				dialog.ShowError(fmt.Errorf("IP %q is not inside route %s", ipE.Text, r.CIDR), w)
				return
			}
			tp, err := strconv.Atoi(strings.TrimSpace(portE.Text))
			if err != nil || tp < 1 || tp > 65535 {
				dialog.ShowError(fmt.Errorf("target port must be 1..65535"), w)
				return
			}
			lp, err := strconv.Atoi(strings.TrimSpace(localE.Text))
			if err != nil || lp < 0 || lp > 65535 {
				dialog.ShowError(fmt.Errorf("local port must be 0..65535"), w)
				return
			}
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: lp})
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			mu.Lock()
			if prev := tunnelStops[r.ID]; prev != nil {
				prev()
			}
			tunnelStops[r.ID] = func() {
				cancel()
				_ = listener.Close()
			}
			mu.Unlock()
			status.SetText(fmt.Sprintf("VPN Tunnel listening on %s -> %s:%d via %s (%s)", listener.Addr(), addr, tp, w.device.Host, r.CIDR))
			go func() {
				for {
					conn, err := listener.AcceptTCP()
					if err != nil {
						return
					}
					go b.relayVPNTarget(ctx, deviceID, addr.String(), uint16(tp), conn)
				}
			}()
		}, w)
	}

	var proxyBtn *widget.Button
	toggleReverseProxy := func() {
		if browserServer() != "" {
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
			status.SetText(fmt.Sprintf("Reverse Proxy listening on %s (SOCKS5 & HTTP CONNECT) for active routes on %s", proxyAddr, w.device.Host))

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
			fyne.NewMenuItem("Tunnel IP in CIDR", tunnelViaRoute),
			fyne.NewMenuItem("Delete", deleteRule),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Refresh", reload),
		}
	}

	addBtn := primary("Add Route", theme.ContentAddIcon(), func() { openEditor(nil) })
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

func (b *dashboard) openVPNStream(ctx context.Context, deviceID int64, ip string, port uint16) (*client.Stream, func() bool, error) {
	st, err := b.api.OpenSession(deviceID, protocol.VPNRoutesSession)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { st.Close() })
	st.SetReadLimit(64 << 10)
	if err := st.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "connect", TargetIP: ip, TargetPort: port}, 10*time.Second); err != nil {
		stop()
		st.Close()
		return nil, nil, err
	}
	var rep protocol.VPNRoutesFrame
	_ = st.SetReadDeadline(time.Now().Add(20 * time.Second))
	if err := st.ReadJSON(&rep); err != nil {
		stop()
		st.Close()
		return nil, nil, err
	}
	if rep.Kind != "ready" {
		stop()
		st.Close()
		return nil, nil, fmt.Errorf("device connection failed: %s", rep.Error)
	}
	_ = st.SetReadDeadline(time.Time{})
	return st, stop, nil
}

func (b *dashboard) relayVPNTarget(ctx context.Context, deviceID int64, ip string, port uint16, conn *net.TCPConn) {
	defer conn.Close()
	st, stop, err := b.openVPNStream(ctx, deviceID, ip, port)
	if err != nil {
		return
	}
	defer stop()
	defer st.Close()
	_ = st.RelayTCP(ctx, conn)
}

// handleVPNProxyConn accepts either SOCKS5 or HTTP CONNECT on the local Admin Reverse Proxy
// and tunnels connections matching an active CIDR route through the target device.
func (b *dashboard) handleVPNProxyConn(ctx context.Context, deviceID int64, conn *net.TCPConn, allowed func(string) bool) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	first, err := br.Peek(1)
	if err != nil || len(first) == 0 {
		return
	}
	if first[0] == 0x05 {
		// SOCKS5 handshake
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		methods := make([]byte, int(hdr[1]))
		if _, err := io.ReadFull(br, methods); err != nil {
			return
		}
		_, _ = conn.Write([]byte{0x05, 0x00}) // No auth on local loopback

		var req [4]byte
		if _, err := io.ReadFull(br, req[:]); err != nil || req[1] != 0x01 {
			_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		var host string
		switch req[3] {
		case 0x01: // IPv4
			var ip [4]byte
			if _, err := io.ReadFull(br, ip[:]); err != nil {
				return
			}
			host = net.IP(ip[:]).String()
		case 0x03: // Domain
			l, err := br.ReadByte()
			if err != nil {
				return
			}
			d := make([]byte, int(l))
			if _, err := io.ReadFull(br, d); err != nil {
				return
			}
			host = string(d)
		case 0x04: // IPv6
			var ip [16]byte
			if _, err := io.ReadFull(br, ip[:]); err != nil {
				return
			}
			host = net.IP(ip[:]).String()
		default:
			_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		var pb [2]byte
		if _, err := io.ReadFull(br, pb[:]); err != nil {
			return
		}
		port := binary.BigEndian.Uint16(pb[:])
		if !allowed(host) {
			_, _ = conn.Write([]byte{0x05, 0x02, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		st, stop, err := b.openVPNStream(ctx, deviceID, host, port)
		if err != nil {
			_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		defer stop()
		defer st.Close()
		if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
			return
		}
		flushBufferedAndRelay(ctx, st, conn, br)
		return
	}

	// HTTP CONNECT
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		_, _ = io.WriteString(conn, "HTTP/1.1 405 Method Not Allowed\r\n\r\n")
		return
	}
	host, portStr, err := net.SplitHostPort(req.Host)
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
		return
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 || !allowed(host) {
		_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	st, stop, err := b.openVPNStream(ctx, deviceID, host, uint16(p))
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	defer stop()
	defer st.Close()
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	flushBufferedAndRelay(ctx, st, conn, br)
}

func flushBufferedAndRelay(ctx context.Context, st *client.Stream, conn *net.TCPConn, br *bufio.Reader) {
	// Drain any already-buffered bytes in protocol-sized chunks before handing the raw TCPConn to RelayTCP.
	for br.Buffered() > 0 {
		n := br.Buffered()
		if n > protocol.PortForwardChunkSize {
			n = protocol.PortForwardChunkSize
		}
		chunk := make([]byte, n)
		read, err := br.Read(chunk)
		if read > 0 {
			if werr := st.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "data", Data: chunk[:read]}, 10*time.Second); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
	_ = st.RelayTCP(ctx, conn)
}
