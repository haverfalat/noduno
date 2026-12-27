package activity

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
)

type systemMonitor struct {
	lastWall      time.Time
	lastTZ        string
	lastHost      string
	cpuHighStreak int
	ramHighStreak int
	swapAlerted   bool
	thermalAlert  map[string]bool
}

func newSystemMonitor(emit eventEmitFn, enabled bool) *systemMonitor {
	tz, _ := time.Now().Zone()
	hostname, _ := os.Hostname()
	m := &systemMonitor{
		lastWall:     time.Now(),
		lastTZ:       tz,
		lastHost:     hostname,
		thermalAlert: map[string]bool{},
	}
	if enabled {
		meta := map[string]any{
			"os": runtime.GOOS, "arch": runtime.GOARCH, "host": hostname, "timezone": tz,
		}
		if info, err := host.Info(); err == nil {
			meta["boot_time"] = time.Unix(int64(info.BootTime), 0).UTC().Format(time.RFC3339)
			meta["uptime_sec"] = info.Uptime
			meta["platform"] = info.Platform
			meta["platform_version"] = info.PlatformVersion
			meta["kernel_version"] = info.KernelVersion
		}
		emit("system.startup", hostname, events.SevInfo, meta)
	}
	return m
}

func (m *systemMonitor) onShutdown(reason string, emit eventEmitFn) {
	hostname, _ := os.Hostname()
	meta := map[string]any{"host": hostname, "reason": reason}
	if info, err := host.Info(); err == nil {
		meta["uptime_sec"] = info.Uptime
	}
	emit("system.shutdown", reason, events.SevInfo, meta)
}

func (m *systemMonitor) tickFast(now time.Time, emit eventEmitFn) {
	wallDelta := now.Unix() - m.lastWall.Unix()
	if wallDelta > 30 {
		emit("system.wake", fmt.Sprintf("resumed after %ds", wallDelta), events.SevInfo, map[string]any{
			"slept_sec": wallDelta,
		})
	} else if wallDelta < -10 {
		emit("system.clock.jump", fmt.Sprintf("clock jumped backwards by %ds", -wallDelta), events.SevWarn, map[string]any{
			"delta_sec": wallDelta,
		})
	}
	m.lastWall = now
}

func (m *systemMonitor) tickSlow(emit eventEmitFn) {
	if tz, _ := time.Now().Zone(); tz != "" && tz != m.lastTZ {
		emit("system.timezone.changed", m.lastTZ+" -> "+tz, events.SevInfo, map[string]any{
			"old_tz": m.lastTZ, "new_tz": tz,
		})
		m.lastTZ = tz
	}
	if h, err := os.Hostname(); err == nil && h != "" && h != m.lastHost {
		emit("system.hostname.changed", m.lastHost+" -> "+h, events.SevWarn, map[string]any{
			"old_host": m.lastHost, "new_host": h,
		})
		m.lastHost = h
	}

	// Sustained CPU spike (>95% for 2 consecutive 30s ticks)
	if pcts, err := cpu.Percent(0, false); err == nil && len(pcts) > 0 {
		if pcts[0] >= 95 {
			m.cpuHighStreak++
			if m.cpuHighStreak == 2 {
				pid, name, exe := topCPUProcess()
				emit("system.cpu.spike", fmt.Sprintf("%.1f%% (%s)", pcts[0], name), events.SevWarn, map[string]any{
					"cpu_pct": pcts[0], "top_pid": pid, "top_process": name, "top_exe": exe,
				})
			}
		} else {
			m.cpuHighStreak = 0
		}
	}

	// Sustained RAM spike (>95% for 2 consecutive 30s ticks)
	if vm, err := mem.VirtualMemory(); err == nil {
		if vm.UsedPercent >= 95 {
			m.ramHighStreak++
			if m.ramHighStreak == 2 {
				pid, name, exe := topRAMProcess()
				emit("system.memory.spike", fmt.Sprintf("%.1f%% (%s)", vm.UsedPercent, name), events.SevWarn, map[string]any{
					"mem_pct": vm.UsedPercent, "top_pid": pid, "top_process": name, "top_exe": exe,
				})
			}
		} else {
			m.ramHighStreak = 0
		}
	}

	// Swap exhaustion (>90%)
	if sw, err := mem.SwapMemory(); err == nil && sw.Total > 0 {
		if sw.UsedPercent >= 90 && !m.swapAlerted {
			m.swapAlerted = true
			emit("system.swap.high", fmt.Sprintf("%.1f%% swap used", sw.UsedPercent), events.SevWarn, map[string]any{
				"swap_pct": sw.UsedPercent,
			})
		} else if sw.UsedPercent < 80 {
			m.swapAlerted = false
		}
	}

	// Thermal overheating (>92 C)
	hw := sysmgmt.DiscoverHardware()
	for _, s := range hw.Sensors {
		if s.TempC >= 92 && !m.thermalAlert[s.Name] {
			m.thermalAlert[s.Name] = true
			emit("system.thermal.high", fmt.Sprintf("%s %.1fC", s.Name, s.TempC), events.SevWarn, map[string]any{
				"sensor": s.Name, "temp_c": s.TempC,
			})
		} else if s.TempC < 82 {
			delete(m.thermalAlert, s.Name)
		}
	}
}

func topCPUProcess() (int32, string, string) {
	procs, err := process.Processes()
	if err != nil {
		return 0, "", ""
	}
	var bestPID int32
	var bestName, bestExe string
	var bestPct float64
	for _, p := range procs {
		pct, err := p.CPUPercent()
		if err != nil || pct <= bestPct {
			continue
		}
		bestPct = pct
		bestPID = p.Pid
		bestName, _ = p.Name()
		bestExe, _ = p.Exe()
	}
	return bestPID, bestName, bestExe
}

func topRAMProcess() (int32, string, string) {
	procs, err := process.Processes()
	if err != nil {
		return 0, "", ""
	}
	var bestPID int32
	var bestName, bestExe string
	var bestPct float32
	for _, p := range procs {
		pct, err := p.MemoryPercent()
		if err != nil || pct <= bestPct {
			continue
		}
		bestPct = pct
		bestPID = p.Pid
		bestName, _ = p.Name()
		bestExe, _ = p.Exe()
	}
	return bestPID, bestName, bestExe
}
