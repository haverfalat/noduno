package network

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/state"
	"noduno/pkg/protocol"
)

func (b *Handler) openVPNTunnel(w state.DeviceContext, selectedRule func() (protocol.VPNRouteRule, bool), replaceTunnel func(int64, func()), status *widget.Label) {
	if adminplatform.BrowserServer() != "" {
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
		replaceTunnel(r.ID, func() {
			cancel()
			_ = listener.Close()
		})
		status.SetText(fmt.Sprintf("VPN Tunnel listening on %s -> %s:%d via %s (%s)", listener.Addr(), addr, tp, w.Device.Host, r.CIDR))
		go func() {
			for {
				conn, err := listener.AcceptTCP()
				if err != nil {
					return
				}
				go b.relayVPNTarget(ctx, w.Device.ID, addr.String(), uint16(tp), conn)
			}
		}()
	}, w)
}
