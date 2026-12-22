package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/client"
	"noduno/internal/configuration"
	"noduno/internal/protocol"
)

var (
	agentCfgMu     sync.RWMutex
	agentCfg       = configuration.DefaultAgentConfig()
	demoStateMu    sync.RWMutex
	demoLiveActive bool
	demoLiveMode   string
)

func setDemoLiveState(active bool, mode string) {
	demoStateMu.Lock()
	demoLiveActive = active
	demoLiveMode = mode
	demoStateMu.Unlock()
}

func getDemoLiveState() (bool, string) {
	demoStateMu.RLock()
	defer demoStateMu.RUnlock()
	return demoLiveActive, demoLiveMode
}

func getAgentConfig() protocol.AgentConfig {
	agentCfgMu.RLock()
	defer agentCfgMu.RUnlock()
	return agentCfg
}

func setAgentConfig(c protocol.AgentConfig) protocol.AgentConfig {
	agentCfgMu.Lock()
	defer agentCfgMu.Unlock()
	if c.HeartbeatSec >= configuration.MinHeartbeatSec && c.HeartbeatSec <= configuration.MaxHeartbeatSec {
		agentCfg.HeartbeatSec = c.HeartbeatSec
	}
	if c.MonitorSec >= configuration.MinMonitorSec && c.MonitorSec <= configuration.MaxMonitorSec {
		agentCfg.MonitorSec = c.MonitorSec
	}
	agentCfg.AllowScreen = c.AllowScreen
	agentCfg.AllowCamera = c.AllowCamera
	agentCfg.AllowAudio = c.AllowAudio
	return agentCfg
}

func nativeSysMgmt(conn *client.Stream) {
	var writeMu sync.Mutex
	send := func(f protocol.SysMgmtFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteJSON(f)
	}

	demoStarted := false
	defer func() {
		if demoStarted {
			setDemoLiveState(false, "")
			_ = stopDemoViewer()
		}
	}()

	for {
		var req protocol.SysMgmtFrame
		mf, isMedia, err := conn.ReadMediaOrJSON(&req)
		if err != nil {
			return
		}
		if isMedia {
			_ = pushDemoFrame(mf.Data)
			continue
		}
		reply := protocol.SysMgmtFrame{ID: req.ID, Op: req.Op}
		if strings.HasPrefix(req.Op, "clip.") {
			if err := desktopAccessError(); err != nil {
				reply.Error = err.Error()
				if send(reply) != nil {
					return
				}
				continue
			}
		}
		switch req.Op {
		case "proc.list":
			reply.Processes = listDetailedProcesses()
			reply.OK = true
		case "proc.kill":
			if err := terminateProcess(req.PID, req.Force); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "svc.list":
			svcs, err := listServices()
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.Services = svcs
				reply.OK = true
			}
		case "svc.start", "svc.stop", "svc.restart":
			if err := controlService(req.Service, strings.TrimPrefix(req.Op, "svc.")); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "svc.startup":
			if err := setServiceStartup(req.Service, req.Startup); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "reg.list":
			k, err := listRegistryKey(req.Path)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.Registry = k
				reply.OK = true
			}
		case "reg.set":
			if err := setRegistryValue(req.Path, req.Name, req.ValueType, req.ValueData); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "reg.delete":
			if err := deleteRegistryEntry(req.Path, req.Name); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "reg.mkdir":
			if err := createRegistryKey(req.Path); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "reg.search":
			matches, err := searchRegistry(req.Path, req.Query)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.RegMatches = matches
				reply.OK = true
			}
		case "reg.export":
			txt, err := exportRegistry(req.Path)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.ExportText = txt
				reply.OK = true
			}
		case "hw.list":
			hw := discoverHardware()
			reply.Hardware = &hw
			reply.OK = true
		case "hw.eject":
			if err := opticalControl(req.DriveID, true); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "hw.close_tray":
			if err := opticalControl(req.DriveID, false); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "agent.config.get":
			cfg := getAgentConfig()
			reply.Config = &cfg
			reply.OK = true
		case "agent.config.set":
			if req.Config != nil {
				cfg := setAgentConfig(*req.Config)
				reply.Config = &cfg
				reply.OK = true
			} else {
				reply.Error = "missing config"
			}
		case "ui.popup":
			if req.Popup == nil {
				reply.Error = "missing popup request"
			} else if req.Popup.AutoOpen && runtime.GOOS != "windows" {
				rawURL := strings.TrimSpace(req.Popup.LinkURL)
				if rawURL == "" {
					rawURL = strings.TrimSpace(req.Popup.ActionURL)
				}
				u, err := protocol.WebsiteURL(rawURL)
				if err != nil {
					reply.Error = err.Error()
				} else if err := openURLImmediately(u.String()); err != nil {
					reply.Error = err.Error()
				} else {
					reply.PopupRes = &protocol.PopupResult{Clicked: "Open", OpenedLink: true}
					reply.OK = true
				}
			} else {
				res, err := showNativePopup(*req.Popup)
				if err != nil {
					reply.Error = err.Error()
				} else {
					reply.PopupRes = &res
					reply.OK = true
				}
			}
		case "net.conns":
			reply.Connections = listNetConnections()
			reply.OK = true
		case "net.diag":
			out, err := runNetDiag(req.DiagTool, req.DiagTarget)
			reply.DiagOutput = out
			if err != nil && out == "" {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "sec.status":
			st := checkSecurityStatus()
			reply.Security = &st
			reply.OK = true
		case "apps.list":
			reply.Apps = listInstalledApps()
			reply.OK = true
		case "startup.list":
			reply.StartupList = listStartupItems()
			reply.OK = true
		case "tasks.list":
			reply.Tasks = listScheduledTasks()
			reply.OK = true
		case "logs.list":
			reply.Logs = listEventLogs()
			reply.OK = true
		case "power.action":
			if err := runPowerAction(req.PowerAction); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "lock.status":
			st := getDeviceLockState()
			reply.Lock = &st
			reply.OK = true
		case "lock.apply":
			st := protocol.DeviceLockState{}
			if req.Lock != nil {
				st = *req.Lock
			}
			applied, err := applyDeviceLock(st)
			reply.Lock = &applied
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "demo.start":
			cfg := protocol.DemoConfig{Mode: "window"}
			if req.Demo != nil {
				cfg = *req.Demo
			}
			if err := startDemoViewer(cfg); err != nil {
				reply.Error = err.Error()
			} else {
				demoStarted = true
				setDemoLiveState(true, cfg.Mode)
				reply.OK = true
			}
		case "demo.frame":
			if err := pushDemoFrame(req.DemoFrame); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
			if req.ID == "" {
				continue
			}
		case "demo.stop":
			demoStarted = false
			setDemoLiveState(false, "")
			if err := stopDemoViewer(); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "screen.snapshot":
			jpegBytes, err := captureScreenSnapshot(req.SnapshotWidth, req.SnapshotQuality)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.DemoFrame = jpegBytes
				reply.OK = true
			}
		case "agent.restart":
			reply.OK = true
			_ = send(reply)
			time.Sleep(250 * time.Millisecond)
			os.Exit(0)
		case "agent.uninstall":
			reply.OK = true
			_ = send(reply)
			go func() {
				time.Sleep(350 * time.Millisecond)
				if exe, err := os.Executable(); err == nil && exe != "" {
					args := []string{"-uninstall"}
					if os.Getenv("NODUNO_USER_AGENT") == "1" {
						args = append(args, "-user")
					}
					_ = exec.Command(exe, args...).Start()
				}
			}()
		case "open.path":
			if err := openRemotePath(req.Path); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
			}
		case "media.play", "media.pause", "media.resume", "media.stop", "media.seek", "media.volume", "media.mute", "media.status":
			st, err := handleMediaOp(req.Op, req.MediaReq)
			if err != nil {
				reply.Error = err.Error()
			} else {
				reply.MediaState = &st
				reply.OK = true
			}
		case "loc.get":
			loc := getDeviceLocation()
			reply.Location = &loc
			reply.OK = true
		case "clip.get":
			txt := getClipboardText()
			truncated := false
			const maxClip = configuration.MaxClipboardBytes
			if len(txt) > maxClip {
				txt = txt[:maxClip]
				truncated = true
			}
			fmtName := "text/plain"
			if txt == "" {
				fmtName = "empty"
			}
			reply.Clipboard = &protocol.ClipboardInfo{
				Available: true,
				Format:    fmtName,
				Text:      txt,
				ByteSize:  len(txt),
				Truncated: truncated,
				UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			}
			reply.OK = true
		case "clip.set":
			if len(req.ClipText) > configuration.MaxClipboardBytes {
				reply.Error = "clipboard text exceeds size limit"
				break
			}
			if err := setClipboardText(req.ClipText); err != nil {
				reply.Error = err.Error()
				break
			}
			reply.Clipboard = &protocol.ClipboardInfo{
				Available: true,
				Format:    "text/plain",
				ByteSize:  len(req.ClipText),
				UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			}
			reply.OK = true
		case "clip.clear":
			if err := setClipboardText(""); err != nil {
				reply.Error = err.Error()
				break
			}
			reply.Clipboard = &protocol.ClipboardInfo{
				Available: true,
				Format:    "empty",
				ByteSize:  0,
				UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			}
			reply.OK = true
		default:
			reply.Error = "unknown sysmgmt op: " + req.Op
		}
		if err := send(reply); err != nil {
			return
		}
	}
}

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
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "darwin":
		return exec.Command("open", rawURL).Start()
	case "linux":
		return exec.Command("xdg-open", rawURL).Start()
	default:
		return fmt.Errorf("direct URL launch unsupported on %s", runtime.GOOS)
	}
}
