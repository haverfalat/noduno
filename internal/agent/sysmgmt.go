package agent

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/pkg/client"
	"noduno/pkg/deployment"
	"noduno/pkg/protocol"
)

var (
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

func nativeSysMgmt(conn *client.Stream) {
	var writeMu sync.Mutex
	send := func(f protocol.SysMgmtFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteJSON(f)
	}

	mediaID := ""
	demoStarted := false
	defer func() {
		if mediaID != "" {
			_, _ = handleMediaOp("media.stop", &protocol.MediaPlayRequest{Controller: mediaID})
		}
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
			if err := ipc.DesktopAccessError(); err != nil {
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
		case "url.open":
			u, err := protocol.WebsiteURL(req.Path)
			if err != nil {
				reply.Error = err.Error()
			} else if runtime.GOOS == "windows" {
				res, err := showNativePopup(protocol.PopupRequest{
					Title:    "Open Website",
					LinkURL:  u.String(),
					AutoOpen: true,
				})
				if err != nil {
					reply.Error = err.Error()
				} else {
					reply.PopupRes = &res
					reply.OK = true
				}
			} else if err := openURLImmediately(u.String()); err != nil {
				reply.Error = err.Error()
			} else {
				reply.OK = true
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
					userMode := os.Getenv("NODUNO_USER_AGENT") == "1"
					if userMode {
						args = append(args, "-user")
					}
					if cfgServer != "" {
						if inst, _ := deployment.ResolveInstance(cfgServer, userMode); inst != "" {
							args = append(args, "-instance", inst)
						}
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
		case "media.prepare", "media.play", "media.pause", "media.resume", "media.stop", "media.seek", "media.volume", "media.mute", "media.status":
			st, err := handleMediaOp(req.Op, req.MediaReq)
			if err != nil {
				reply.Error = err.Error()
			} else {
				if req.Op == "media.prepare" && req.MediaReq != nil {
					mediaID = req.MediaReq.Controller
				}
				if req.Op == "media.stop" {
					mediaID = ""
				}
				reply.MediaState = &st
				reply.OK = true
			}
		case "loc.get":
			loc := getDeviceLocation()
			reply.Location = &loc
			reply.OK = true
		case "clip.get", "clip.set", "clip.clear":
			applyClipboardOperation(req, &reply)
		default:
			reply.Error = "unknown sysmgmt op: " + req.Op
		}
		if err := send(reply); err != nil {
			return
		}
	}
}
