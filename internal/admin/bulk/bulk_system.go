package bulk

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"noduno/pkg/protocol"
)

func bulkSysInfo(_ context.Context, _ *Handler, d protocol.Device, _ map[string]string) (string, error) {
	if d.Report == nil || d.Report.Metrics == nil {
		return fmt.Sprintf("%s %s, %d CPUs, %s", platform(d.OS), d.Arch, d.CPUs, size(d.Memory)), nil
	}
	m := d.Report.Metrics
	return fmt.Sprintf("%s, CPU %.1f%%, RAM %.1f%%, Disk %.1f%%, Up %dh", platform(d.OS), m.CPUPct, m.MemPct, m.DiskPct, m.UptimeSec/3600), nil
}

func bulkSysSleep(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "sleep"})
	return "Sleep initiated", err
}

func bulkSysReboot(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "restart"})
	return "Reboot initiated", err
}

func bulkSysShutdown(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "shutdown"})
	return "Shutdown initiated", err
}

func bulkSysHardware(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "hw.list"})
	if err != nil || resp.Hardware == nil {
		return "", err
	}
	batt := "none"
	if resp.Hardware.Battery != nil && resp.Hardware.Battery.Present {
		batt = fmt.Sprintf("%d%%", resp.Hardware.Battery.Percent)
	}
	return fmt.Sprintf("USB: %d | Optical: %d | Battery: %s | Sensors: %d",
		len(resp.Hardware.USB), len(resp.Hardware.Optical), batt, len(resp.Hardware.Sensors)), nil
}

func bulkSysEject(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "hw.eject"})
	return "Eject sent", err
}

func bulkSvcRestart(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.restart", Service: p["service"]})
	return "Restarted " + p["service"], err
}

func bulkSvcStart(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.start", Service: p["service"]})
	return "Started " + p["service"], err
}

func bulkSvcStop(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.stop", Service: p["service"]})
	return "Stopped " + p["service"], err
}

func bulkSvcStartup(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.startup", Service: p["service"], Startup: p["startup"]})
	return fmt.Sprintf("Set %s startup=%s", p["service"], p["startup"]), err
}

func bulkSvcList(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.list"})
	if err != nil {
		return "", err
	}
	running, failed := 0, 0
	for _, s := range resp.Services {
		if s.Status == "running" {
			running++
		} else if s.Status == "failed" {
			failed++
		}
	}
	return fmt.Sprintf("%d total (%d running, %d failed)", len(resp.Services), running, failed), nil
}

func bulkProcSearch(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.list"})
	if err != nil {
		return "", err
	}
	q := strings.ToLower(strings.TrimSpace(p["query"]))
	var matched []string
	for _, pr := range resp.Processes {
		if strings.Contains(strings.ToLower(pr.Name), q) {
			matched = append(matched, fmt.Sprintf("%s (PID %d, %.1f%% CPU)", pr.Name, pr.PID, pr.CPU))
		}
	}
	if len(matched) == 0 {
		return "No matching processes", nil
	}
	return fmt.Sprintf("%d match(es): %s", len(matched), strings.Join(matched, ", ")), nil
}

func bulkProcKillName(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.list"})
	if err != nil {
		return "", err
	}
	target := strings.ToLower(strings.TrimSpace(p["name"]))
	force := p["force"] == "true"
	killed := 0
	for _, pr := range resp.Processes {
		if strings.ToLower(pr.Name) == target && !pr.Critical {
			if _, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.kill", PID: pr.PID, Force: force}); err == nil {
				killed++
			}
		}
	}
	return fmt.Sprintf("Terminated %d process(es)", killed), nil
}

func bulkDiagPing(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	resp, err := b.SysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "ping", DiagTarget: p["target"]}, 25*time.Second)
	return resp.DiagOutput, err
}

func bulkDiagDNS(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "dns", DiagTarget: p["target"]})
	return resp.DiagOutput, err
}

func bulkDiagSecurity(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "sec.status"})
	if err != nil || resp.Security == nil {
		return "", err
	}
	return fmt.Sprintf("Firewall: %s | Protection: %s", resp.Security.Firewall, resp.Security.AV), nil
}

func bulkDiagTraceroute(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	resp, err := b.SysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "traceroute", DiagTarget: p["target"]}, 30*time.Second)
	return resp.DiagOutput, err
}

func bulkDiagConns(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "net.conns"})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d active connections", len(resp.Connections)), nil
}

func bulkDiagLogs(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "logs.list"})
	if err != nil {
		return "", err
	}
	var lines []string
	for i, l := range resp.Logs {
		if i >= 25 {
			break
		}
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", l.Level, l.Source, l.Message))
	}
	return fmt.Sprintf("%d log entries\n%s", len(resp.Logs), strings.Join(lines, "\n")), nil
}

func bulkSwApps(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "apps.list"})
	if err != nil {
		return "", err
	}
	var names []string
	for i, a := range resp.Apps {
		if i >= 15 {
			break
		}
		names = append(names, a.Name)
	}
	return fmt.Sprintf("%d apps (sample: %s)", len(resp.Apps), strings.Join(names, ", ")), nil
}

func bulkCfgAgent(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	hb, _ := strconv.Atoi(p["heartbeat"])
	mon, _ := strconv.Atoi(p["monitor"])
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{
		Op: "agent.config.set",
		Config: &protocol.AgentConfig{
			HeartbeatSec: hb, MonitorSec: mon,
		},
	})
	return fmt.Sprintf("Applied (hb=%ds, mon=%ds)", hb, mon), err
}

func bulkAgentRestart(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "agent.restart"})
	return "Restart requested", err
}

func bulkAgentRevoke(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	err := b.API.Do("POST", fmt.Sprintf("/devices/%d/revoke", d.ID), nil, nil)
	return "Revoked", err
}
