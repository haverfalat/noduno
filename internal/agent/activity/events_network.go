package activity

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
)

type ifaceSnap struct {
	up    bool
	addrs string
}

type portSnap struct {
	proto string
	addr  string
	port  uint32
	pid   int32
	proc  string
	exe   string
}

type networkMonitor struct {
	lastSSID       string
	lastIfaces     map[string]ifaceSnap
	lastVPNs       map[string]bool
	lastDNS        string
	lastGateway    string
	lastProxy      string
	lastPubIP      string
	lastPubCheckAt time.Time
	lastPorts      map[string]portSnap
	seenOutbound   map[string]time.Time
	procCache      map[int32]cachedProc
	selfPID        int32
}

type cachedProc struct {
	name string
	exe  string
}

func newNetworkMonitor() *networkMonitor {
	ifaces := snapshotIfaces()
	return &networkMonitor{
		lastSSID:     currentWifiSSID(),
		lastIfaces:   ifaces,
		lastVPNs:     extractVPNIfaces(ifaces),
		lastDNS:      snapshotDNSServers(),
		lastGateway:  snapshotDefaultGateway(),
		lastProxy:    snapshotSystemProxy(),
		lastPorts:    snapshotListeningPorts(),
		seenOutbound: map[string]time.Time{},
		procCache:    map[int32]cachedProc{},
		selfPID:      int32(os.Getpid()),
	}
}

func (m *networkMonitor) tickNetwork(emit eventEmitFn) {
	changed := false

	ssid := currentWifiSSID()
	if ssid != m.lastSSID {
		changed = true
		switch {
		case m.lastSSID == "" && ssid != "":
			emit("network.wifi.connected", ssid, events.SevInfo, map[string]any{"ssid": ssid})
		case m.lastSSID != "" && ssid == "":
			emit("network.wifi.disconnected", m.lastSSID, events.SevInfo, map[string]any{"old_ssid": m.lastSSID})
		default:
			emit("network.wifi.switched", m.lastSSID+" -> "+ssid, events.SevInfo, map[string]any{"old_ssid": m.lastSSID, "new_ssid": ssid})
		}
		m.lastSSID = ssid
	}

	curIfaces := snapshotIfaces()
	if diffIfaces(m.lastIfaces, curIfaces, emit) {
		changed = true
	}
	m.lastIfaces = curIfaces

	curVPNs := extractVPNIfaces(curIfaces)
	for name := range curVPNs {
		if !m.lastVPNs[name] {
			changed = true
			emit("network.vpn.connected", name, events.SevInfo, map[string]any{
				"interface": name, "addrs": curIfaces[name].addrs,
			})
		}
	}
	for name := range m.lastVPNs {
		if !curVPNs[name] {
			changed = true
			emit("network.vpn.disconnected", name, events.SevInfo, map[string]any{"interface": name})
		}
	}
	m.lastVPNs = curVPNs

	curDNS := snapshotDNSServers()
	if curDNS != "" && m.lastDNS != "" && curDNS != m.lastDNS {
		changed = true
		emit("network.dns.changed", curDNS, events.SevInfo, map[string]any{
			"old_dns": m.lastDNS, "new_dns": curDNS,
		})
	}
	if curDNS != "" {
		m.lastDNS = curDNS
	}

	curGW := snapshotDefaultGateway()
	if curGW != "" && m.lastGateway != "" && curGW != m.lastGateway {
		changed = true
		emit("network.gateway.changed", m.lastGateway+" -> "+curGW, events.SevInfo, map[string]any{
			"old_gateway": m.lastGateway, "new_gateway": curGW,
		})
	}
	if curGW != "" {
		m.lastGateway = curGW
	}

	curProxy := snapshotSystemProxy()
	if curProxy != m.lastProxy {
		emit("network.proxy.changed", curProxy, events.SevWarn, map[string]any{
			"old_proxy": m.lastProxy, "new_proxy": curProxy,
		})
		m.lastProxy = curProxy
	}

	if changed && time.Since(m.lastPubCheckAt) > 30*time.Second {
		m.lastPubCheckAt = time.Now()
		go m.checkPublicIP(emit)
	}
}

func (m *networkMonitor) checkPublicIP(emit eventEmitFn) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.ipify.org", nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return
	}
	ip := strings.TrimSpace(string(body))
	if net.ParseIP(ip) == nil {
		return
	}
	if m.lastPubIP != "" && ip != m.lastPubIP {
		emit("network.public_ip.changed", m.lastPubIP+" -> "+ip, events.SevInfo, map[string]any{
			"old_ip": m.lastPubIP, "new_ip": ip,
		})
	}
	m.lastPubIP = ip
}

func (m *networkMonitor) lookupProc(pid int32) (string, string) {
	if pid <= 0 {
		return "", ""
	}
	if cp, ok := m.procCache[pid]; ok {
		return cp.name, cp.exe
	}
	if p, err := process.NewProcess(pid); err == nil {
		name, _ := p.Name()
		exe, _ := p.Exe()
		m.procCache[pid] = cachedProc{name: name, exe: exe}
		return name, exe
	}
	return "", ""
}

func (m *networkMonitor) tickConnections(emit eventEmitFn, logPorts, logOutbound bool) {
	if !logPorts && !logOutbound {
		return
	}
	conns, err := gnet.Connections("inet")
	if err != nil {
		return
	}
	if len(m.procCache) > 1024 {
		clear(m.procCache)
	}
	if logPorts {
		m.diffPorts(conns, emit)
	}
	if logOutbound {
		m.diffOutbound(conns, emit)
	}
}

func (m *networkMonitor) diffPorts(conns []gnet.ConnectionStat, emit eventEmitFn) {
	cur := extractListeningPorts(conns, m.lookupProc)
	emitted := 0
	for k, p := range cur {
		if _, existed := m.lastPorts[k]; !existed && emitted < 12 {
			emitted++
			detail := fmt.Sprintf("%s %s:%d (%s)", p.proto, p.addr, p.port, p.proc)
			emit("network.port.opened", detail, events.SevInfo, map[string]any{
				"proto": p.proto, "addr": p.addr, "port": p.port,
				"pid": p.pid, "process": p.proc, "exe_path": p.exe,
			})
		}
	}
	for k, p := range m.lastPorts {
		if _, exists := cur[k]; !exists && emitted < 12 {
			emitted++
			detail := fmt.Sprintf("%s %s:%d (%s)", p.proto, p.addr, p.port, p.proc)
			emit("network.port.closed", detail, events.SevInfo, map[string]any{
				"proto": p.proto, "addr": p.addr, "port": p.port,
				"pid": p.pid, "process": p.proc, "exe_path": p.exe,
			})
		}
	}
	m.lastPorts = cur
}

func (m *networkMonitor) diffOutbound(conns []gnet.ConnectionStat, emit eventEmitFn) {
	now := time.Now()
	if len(m.seenOutbound) > 512 {
		cutoff := now.Add(-10 * time.Minute)
		for k, t := range m.seenOutbound {
			if t.Before(cutoff) {
				delete(m.seenOutbound, k)
			}
		}
	}
	emitted := 0
	for _, c := range conns {
		if c.Type == 2 || c.Status != "ESTABLISHED" || c.Raddr.IP == "" || c.Raddr.Port == 0 || c.Pid == m.selfPID {
			continue
		}
		if c.Raddr.IP == "127.0.0.1" || c.Raddr.IP == "::1" || c.Raddr.IP == "0.0.0.0" {
			continue
		}
		procName, exePath := m.lookupProc(c.Pid)
		key := fmt.Sprintf("%s|%s|%d", procName, c.Raddr.IP, c.Raddr.Port)
		if prev, ok := m.seenOutbound[key]; ok && now.Sub(prev) < 10*time.Minute {
			continue
		}
		m.seenOutbound[key] = now
		if emitted < 12 {
			emitted++
			detail := fmt.Sprintf("%s -> %s:%d", procName, c.Raddr.IP, c.Raddr.Port)
			emit("network.outbound.connected", detail, events.SevInfo, map[string]any{
				"process": procName, "exe_path": exePath, "pid": c.Pid,
				"remote_ip": c.Raddr.IP, "remote_port": c.Raddr.Port, "local_port": c.Laddr.Port,
			})
		}
	}
}

func snapshotDefaultGateway() string {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/net/route")
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(string(b), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[1] == "00000000" {
				var g uint32
				if _, err := fmt.Sscanf(fields[2], "%x", &g); err == nil {
					ip := net.IPv4(byte(g), byte(g>>8), byte(g>>16), byte(g>>24))
					return fields[0] + " " + ip.String()
				}
			}
		}
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "route", "-n", "get", "default").Output(); err == nil {
			var gw, ifc string
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "gateway:") {
					gw = strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
				} else if strings.HasPrefix(line, "interface:") {
					ifc = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
				}
			}
			if gw != "" {
				return strings.TrimSpace(ifc + " " + gw)
			}
		}
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "route", "print", "0.0.0.0").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 4 && fields[0] == "0.0.0.0" && fields[1] == "0.0.0.0" && net.ParseIP(fields[2]) != nil {
					return fields[2]
				}
			}
		}
	}
	return ""
}

func snapshotSystemProxy() string {
	switch runtime.GOOS {
	case "windows":
		if k, err := sysmgmt.ListRegistryKey(`HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`); err == nil && k != nil {
			var enabled, server string
			for _, v := range k.Values {
				if strings.EqualFold(v.Name, "ProxyEnable") {
					enabled = strings.TrimSpace(v.Data)
				} else if strings.EqualFold(v.Name, "ProxyServer") {
					server = strings.TrimSpace(v.Data)
				}
			}
			if enabled == "1" && server != "" {
				return server
			}
		}
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output(); err == nil {
			var parts []string
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if strings.Contains(line, "HTTPProxy :") || strings.Contains(line, "HTTPSProxy :") || strings.Contains(line, "SOCKSProxy :") {
					parts = append(parts, line)
				}
			}
			sort.Strings(parts)
			return strings.Join(parts, "; ")
		}
	case "linux":
		var parts []string
		for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				parts = append(parts, k+"="+v)
			}
		}
		sort.Strings(parts)
		return strings.Join(parts, "; ")
	}
	return ""
}

func snapshotIfaces() map[string]ifaceSnap {
	out := map[string]ifaceSnap{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		var list []string
		for _, a := range addrs {
			list = append(list, a.String())
		}
		sort.Strings(list)
		out[ifc.Name] = ifaceSnap{
			up:    ifc.Flags&net.FlagUp != 0,
			addrs: strings.Join(list, ", "),
		}
	}
	return out
}

func diffIfaces(prev, cur map[string]ifaceSnap, emit eventEmitFn) bool {
	changed := false
	for name, c := range cur {
		p, existed := prev[name]
		if !existed {
			changed = true
			emit("network.interface.added", name, events.SevInfo, map[string]any{"interface": name, "up": c.up, "addrs": c.addrs})
			continue
		}
		if c.up != p.up {
			changed = true
			act := "network.interface.down"
			if c.up {
				act = "network.interface.up"
			}
			emit(act, name, events.SevInfo, map[string]any{"interface": name, "addrs": c.addrs})
		} else if c.addrs != p.addrs {
			changed = true
			emit("network.ip.changed", name+": "+c.addrs, events.SevInfo, map[string]any{
				"interface": name, "old_addrs": p.addrs, "new_addrs": c.addrs,
			})
		}
	}
	for name := range prev {
		if _, exists := cur[name]; !exists {
			changed = true
			emit("network.interface.removed", name, events.SevInfo, map[string]any{"interface": name})
		}
	}
	return changed
}

func extractVPNIfaces(ifaces map[string]ifaceSnap) map[string]bool {
	out := map[string]bool{}
	for name, snap := range ifaces {
		if !snap.up {
			continue
		}
		low := strings.ToLower(name)
		for _, pfx := range []string{"tun", "tap", "wg", "utun", "ppp", "tailscale", "zt", "nordlynx", "proton", "cscotun", "wireguard", "openvpn"} {
			if strings.HasPrefix(low, pfx) || strings.Contains(low, "vpn") || strings.Contains(low, "wintun") {
				out[name] = true
				break
			}
		}
	}
	return out
}

func snapshotDNSServers() string {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/etc/resolv.conf")
		if err != nil {
			return ""
		}
		var servers []string
		for _, line := range strings.Split(string(b), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "nameserver" {
				servers = append(servers, fields[1])
			}
		}
		sort.Strings(servers)
		return strings.Join(servers, ", ")
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "scutil", "--dns").Output()
		if err != nil {
			return ""
		}
		seen := map[string]bool{}
		var servers []string
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && strings.HasPrefix(fields[0], "nameserver[") && !seen[fields[2]] {
				seen[fields[2]] = true
				servers = append(servers, fields[2])
			}
		}
		sort.Strings(servers)
		return strings.Join(servers, ", ")
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "netsh", "interface", "ip", "show", "dnsservers").Output()
		if err != nil {
			return ""
		}
		seen := map[string]bool{}
		var servers []string
		for _, line := range strings.Split(string(out), "\n") {
			for _, f := range strings.Fields(line) {
				if net.ParseIP(f) != nil && !seen[f] {
					seen[f] = true
					servers = append(servers, f)
				}
			}
		}
		sort.Strings(servers)
		return strings.Join(servers, ", ")
	}
	return ""
}

func snapshotListeningPorts() map[string]portSnap {
	conns, err := gnet.Connections("inet")
	if err != nil {
		return map[string]portSnap{}
	}
	cache := map[int32]cachedProc{}
	return extractListeningPorts(conns, func(pid int32) (string, string) {
		if pid <= 0 {
			return "", ""
		}
		if cp, ok := cache[pid]; ok {
			return cp.name, cp.exe
		}
		if p, err := process.NewProcess(pid); err == nil {
			n, _ := p.Name()
			e, _ := p.Exe()
			cache[pid] = cachedProc{name: n, exe: e}
			return n, e
		}
		return "", ""
	})
}

func extractListeningPorts(conns []gnet.ConnectionStat, lookup func(int32) (string, string)) map[string]portSnap {
	out := map[string]portSnap{}
	for _, c := range conns {
		if c.Status != "LISTEN" && c.Status != "" {
			continue
		}
		if c.Laddr.Port == 0 {
			continue
		}
		proto := "tcp"
		if c.Type == 2 {
			proto = "udp"
		}
		key := fmt.Sprintf("%s:%s:%d", proto, c.Laddr.IP, c.Laddr.Port)
		if _, exists := out[key]; exists {
			continue
		}
		procName, exePath := lookup(c.Pid)
		out[key] = portSnap{
			proto: proto,
			addr:  c.Laddr.IP,
			port:  c.Laddr.Port,
			pid:   c.Pid,
			proc:  procName,
			exe:   exePath,
		}
	}
	return out
}
