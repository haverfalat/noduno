package activity

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
)

var (
	hwExtraToolsOnce sync.Once
	hwBluetoothctl   string
	hwLpstat         string
	hwSmartctl       string
)

func initHwExtraTools() {
	hwExtraToolsOnce.Do(func() {
		hwBluetoothctl, _ = exec.LookPath("bluetoothctl")
		hwLpstat, _ = exec.LookPath("lpstat")
		hwSmartctl, _ = exec.LookPath("smartctl")
	})
}

type hardwareExtraMonitor struct {
	lastBT       map[string]string
	lastPrinters map[string]bool
	lastJobs     map[string]string
	smartWarned  map[string]bool
}

func newHardwareExtraMonitor() *hardwareExtraMonitor {
	return &hardwareExtraMonitor{
		lastBT:       snapshotBluetooth(),
		lastPrinters: snapshotPrinters(),
		lastJobs:     snapshotPrintJobs(),
		smartWarned:  map[string]bool{},
	}
}

func (m *hardwareExtraMonitor) tickSlow(emit eventEmitFn) {
	// Bluetooth connected devices
	curBT := snapshotBluetooth()
	for id, name := range curBT {
		if _, existed := m.lastBT[id]; !existed {
			emit("hardware.bluetooth.connected", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	for id, name := range m.lastBT {
		if _, exists := curBT[id]; !exists {
			emit("hardware.bluetooth.disconnected", name, events.SevInfo, map[string]any{"id": id, "name": name})
		}
	}
	m.lastBT = curBT

	// Printers added/removed
	curPrinters := snapshotPrinters()
	for name := range curPrinters {
		if !m.lastPrinters[name] {
			emit("hardware.printer.added", name, events.SevInfo, map[string]any{"printer": name})
		}
	}
	for name := range m.lastPrinters {
		if !curPrinters[name] {
			emit("hardware.printer.removed", name, events.SevInfo, map[string]any{"printer": name})
		}
	}
	m.lastPrinters = curPrinters

	// Print jobs
	curJobs := snapshotPrintJobs()
	for id, desc := range curJobs {
		if _, existed := m.lastJobs[id]; !existed {
			emit("hardware.print.job", desc, events.SevInfo, map[string]any{"job_id": id, "detail": desc})
		}
	}
	m.lastJobs = curJobs
}

func (m *hardwareExtraMonitor) tickVerySlow(emit eventEmitFn) {
	// SMART disk health warnings
	for dev, status := range checkSmartHealth() {
		if !m.smartWarned[dev] {
			m.smartWarned[dev] = true
			emit("hardware.smart.warning", dev+": "+status, events.SevWarn, map[string]any{
				"drive": dev, "status": status,
			})
		}
	}
}

func snapshotBluetooth() map[string]string {
	out := map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		initHwExtraTools()
		if hwBluetoothctl != "" {
			b, err := exec.CommandContext(ctx, hwBluetoothctl, "devices", "Connected").Output()
			if err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 3 && fields[0] == "Device" {
						out[fields[1]] = strings.Join(fields[2:], " ")
					}
				}
			}
		}
	case "darwin":
		if b, err := exec.CommandContext(ctx, "system_profiler", "SPBluetoothDataType").Output(); err == nil {
			inConnected := false
			for _, line := range strings.Split(string(b), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "Connected:") {
					inConnected = true
					continue
				}
				if strings.HasPrefix(t, "Not Connected:") {
					inConnected = false
					continue
				}
				if inConnected && strings.HasSuffix(t, ":") && !strings.Contains(t, "Address:") && !strings.Contains(t, "Services:") {
					name := strings.TrimSuffix(t, ":")
					if name != "" {
						out[name] = name
					}
				}
			}
		}
	case "windows":
		if k, err := sysmgmt.ListRegistryKey(`HKLM\SYSTEM\CurrentControlSet\Services\BTHPORT\Parameters\Devices`); err == nil && k != nil {
			for _, sub := range k.Subkeys {
				name := sub
				if sk, err := sysmgmt.ListRegistryKey(`HKLM\SYSTEM\CurrentControlSet\Services\BTHPORT\Parameters\Devices\` + sub); err == nil && sk != nil {
					for _, v := range sk.Values {
						if strings.EqualFold(v.Name, "Name") && strings.TrimSpace(v.Data) != "" {
							name = strings.TrimSpace(v.Data)
							break
						}
					}
				}
				out[sub] = name
			}
		}
	}
	return out
}

func snapshotPrinters() map[string]bool {
	out := map[string]bool{}
	switch runtime.GOOS {
	case "windows":
		if k, err := sysmgmt.ListRegistryKey(`HKLM\SYSTEM\CurrentControlSet\Control\Print\Printers`); err == nil && k != nil {
			for _, sub := range k.Subkeys {
				if sub != "" {
					out[sub] = true
				}
			}
		}
	case "linux", "darwin":
		initHwExtraTools()
		if hwLpstat != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if b, err := exec.CommandContext(ctx, hwLpstat, "-p").Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 2 && fields[0] == "printer" {
						out[fields[1]] = true
					}
				}
			}
		}
	}
	return out
}

func snapshotPrintJobs() map[string]string {
	out := map[string]string{}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		initHwExtraTools()
		if hwLpstat != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if b, err := exec.CommandContext(ctx, hwLpstat, "-W", "not-completed", "-o").Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						out[fields[0]] = strings.TrimSpace(line)
					}
				}
			}
		}
	}
	return out
}

func checkSmartHealth() map[string]string {
	warnings := map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "windows":
		if b, err := exec.CommandContext(ctx, "wmic", "diskdrive", "get", "Model,Status").Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n")[1:] {
				t := strings.TrimSpace(line)
				if t == "" {
					continue
				}
				fields := strings.Fields(t)
				if len(fields) >= 2 {
					st := fields[len(fields)-1]
					if !strings.EqualFold(st, "OK") {
						model := strings.Join(fields[:len(fields)-1], " ")
						warnings[model] = st
					}
				}
			}
		}
	case "linux", "darwin":
		initHwExtraTools()
		if hwSmartctl != "" {
			if scan, err := exec.CommandContext(ctx, hwSmartctl, "--scan-open").Output(); err == nil {
				for _, line := range strings.Split(string(scan), "\n") {
					fields := strings.Fields(line)
					if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
						continue
					}
					dev := fields[0]
					if h, err := exec.CommandContext(ctx, hwSmartctl, "-H", dev).Output(); err == nil {
						low := strings.ToLower(string(h))
						if strings.Contains(low, "failed") || strings.Contains(low, "bad") {
							warnings[dev] = "SMART health check FAILED"
						}
					}
				}
			}
		}
	}
	return warnings
}
