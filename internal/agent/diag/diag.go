package diag

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"noduno/pkg/protocol"
)

func ListNetConnections() []protocol.NetConnection {
	conns, err := psnet.Connections("all")
	if err != nil {
		return nil
	}
	procNames := map[int32]string{}
	out := make([]protocol.NetConnection, 0, min(len(conns), 250))
	for _, c := range conns {
		if len(out) >= 250 {
			break
		}
		proto := "TCP"
		if c.Type == 2 {
			proto = "UDP"
		}
		pname := ""
		if c.Pid > 0 {
			if n, ok := procNames[c.Pid]; ok {
				pname = n
			} else if p, err := process.NewProcess(c.Pid); err == nil {
				pname, _ = p.Name()
				procNames[c.Pid] = pname
			}
		}
		out = append(out, protocol.NetConnection{
			Proto:  proto,
			Local:  fmt.Sprintf("%s:%d", c.Laddr.IP, c.Laddr.Port),
			Remote: fmt.Sprintf("%s:%d", c.Raddr.IP, c.Raddr.Port),
			State:  c.Status,
			PID:    c.Pid,
			Proc:   pname,
		})
	}
	return out
}

func RunNetDiag(tool, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, ";&|`$") {
		return "", fmt.Errorf("invalid diagnostic target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch tool {
	case "dns":
		addrs, err := net.DefaultResolver.LookupHost(ctx, target)
		if err != nil {
			return "", err
		}
		return "Resolved " + target + ":\n" + strings.Join(addrs, "\n"), nil
	case "ping":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "ping", "-n", "4", target)
		} else {
			cmd = exec.CommandContext(ctx, "ping", "-c", "4", target)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	case "traceroute":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "tracert", "-d", "-h", "15", target)
		} else {
			cmd = exec.CommandContext(ctx, "traceroute", "-n", "-m", "15", target)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	default:
		return "", fmt.Errorf("unknown diagnostic tool: %s", tool)
	}
}

func CheckSecurityStatus() protocol.SecurityStatus {
	st := protocol.SecurityStatus{Firewall: "Unknown", AV: "Unknown", Updates: "Unknown"}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.CommandContext(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate").Output(); err == nil {
			st.Firewall = strings.TrimSpace(string(out))
		}
		if out, err := exec.CommandContext(ctx, "csrutil", "status").Output(); err == nil {
			st.AV = strings.TrimSpace(string(out))
		}
		st.Updates = "macOS Software Update managed"
	case "windows":
		return checkWindowsSecurity()
	case "linux":
		if out, err := exec.CommandContext(ctx, "ufw", "status").Output(); err == nil {
			st.Firewall = strings.TrimSpace(string(out))
		} else {
			st.Firewall = "iptables/nftables"
		}
		st.AV = "Linux LSM/AppArmor"
		st.Updates = "Package manager"
	}
	return st
}

func RunPowerAction(action string) error {
	switch runtime.GOOS {
	case "darwin":
		switch action {
		case "restart":
			return exec.Command("shutdown", "-r", "+0").Start()
		case "shutdown":
			return exec.Command("shutdown", "-h", "+0").Start()
		case "sleep":
			return exec.Command("pmset", "sleepnow").Start()
		default:
			return fmt.Errorf("unsupported power action on macOS: %s", action)
		}
	case "windows":
		switch action {
		case "restart":
			return exec.Command("shutdown", "/r", "/t", "5").Start()
		case "shutdown":
			return exec.Command("shutdown", "/s", "/t", "5").Start()
		case "sleep":
			return exec.Command("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0").Start()
		case "hibernate":
			return exec.Command("shutdown", "/h").Start()
		default:
			return fmt.Errorf("unsupported power action: %s", action)
		}
	case "linux":
		switch action {
		case "restart":
			return exec.Command("systemctl", "reboot").Start()
		case "shutdown":
			return exec.Command("systemctl", "poweroff").Start()
		case "sleep":
			return exec.Command("systemctl", "suspend").Start()
		case "hibernate":
			return exec.Command("systemctl", "hibernate").Start()
		default:
			return fmt.Errorf("unsupported power action: %s", action)
		}
	default:
		return fmt.Errorf("power actions unsupported on this platform")
	}
}
