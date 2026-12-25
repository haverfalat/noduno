package agent

import (
	"runtime"
	"sort"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
	"github.com/skratchdot/open-golang/open"

	"noduno/pkg/protocol"
)

func isCriticalProcess(pid int32, name string) bool {
	if pid <= 1 {
		return true
	}
	lower := strings.ToLower(name)
	switch runtime.GOOS {
	case "windows":
		switch lower {
		case "system", "smss.exe", "csrss.exe", "wininit.exe", "services.exe", "lsass.exe", "winlogon.exe", "svchost.exe":
			return true
		}
	case "darwin":
		switch lower {
		case "kernel_task", "launchd", "windowserver", "loginwindow", "logd", "opendirectoryd":
			return true
		}
	case "linux":
		switch lower {
		case "systemd", "init", "kthreadd", "sshd", "dbus-daemon":
			return true
		}
	}
	return false
}

func listDetailedProcesses() []protocol.ProcessDetail {
	procs, err := process.Processes()
	if err != nil {
		return nil
	}
	out := make([]protocol.ProcessDetail, 0, len(procs))
	for _, p := range procs {
		name, _ := p.Name()
		ppid, _ := p.Ppid()
		usr, _ := p.Username()
		cpuPct, _ := p.CPUPercent()
		memPct, _ := p.MemoryPercent()
		var memBytes uint64
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			memBytes = mi.RSS
		}
		var dRead, dWrite uint64
		if ioStat, err := p.IOCounters(); err == nil && ioStat != nil {
			dRead = ioStat.ReadBytes
			dWrite = ioStat.WriteBytes
		}
		exe, _ := p.Exe()
		cmdline, _ := p.Cmdline()
		started, _ := p.CreateTime()
		out = append(out, protocol.ProcessDetail{
			PID:       p.Pid,
			PPID:      ppid,
			Name:      name,
			User:      usr,
			CPU:       cpuPct,
			MemPct:    memPct,
			MemBytes:  memBytes,
			DiskRead:  dRead,
			DiskWrite: dWrite,
			Exe:       exe,
			Command:   cmdline,
			Started:   started / 1000,
			Critical:  isCriticalProcess(p.Pid, name),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CPU > out[j].CPU })
	if len(out) > 300 {
		out = out[:300]
	}
	return out
}

func terminateProcess(pid int32, force bool) error {
	p, err := process.NewProcess(pid)
	if err != nil {
		return err
	}
	if force {
		return p.Kill()
	}
	return p.Terminate()
}

func openURLImmediately(rawURL string) error {
	return open.Start(rawURL)
}
