package agent

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"noduno/pkg/deployment"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"

	"golang.org/x/term"

	"noduno/internal/agent/activity"
	"noduno/internal/agent/lock"
	"noduno/internal/agent/screen"
	"noduno/pkg/buildinfo"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

type BuildConfig struct {
	Server  string
	Token   string
	Version string
}

var cfgServer, cfgToken, cfgVersion, cfgInstallID string
var cfgProfileID int64
var cfgProfileVersion int
var healthPath string
var presenceHealthy atomic.Bool

func Run(cfg BuildConfig) {
	if cfg.Server != "" {
		cfgServer = cfg.Server
	}
	if cfg.Token != "" {
		cfgToken = cfg.Token
	}
	if cfg.Version != "" {
		cfgVersion = cfg.Version
	}

	debug.SetGCPercent(50)
	debug.SetMemoryLimit(96 << 20)

	server := flag.String("server", client.Local, "Noduno API URL")
	once := flag.Bool("once", false, "report once and exit")
	install := flag.Bool("install", false, "install the system service")
	uninstall := flag.Bool("uninstall", false, "completely uninstall the agent and revoke credentials")
	userMode := flag.Bool("user", false, "use user-session LaunchAgent/service (recommended on macOS for Camera/Mic/Screen)")
	setupPerms := flag.Bool("setup-permissions", false, "request OS permissions (macOS Camera, Microphone, Screen, Accessibility)")
	serviceMode := flag.Bool("service", false, "run the installed supervisor")
	instanceID := flag.String("instance", "", "server instance identifier for side-by-side agent services")
	worker := flag.Bool("worker", false, "run the installed worker")
	configPath := flag.String("config", "", "installed configuration")
	health := flag.String("health", "", "supervisor health marker")
	lease := flag.String("lease", "", "supervisor identity")
	probe := flag.Bool("self-test", false, "verify executable compatibility")
	sessionHelper := flag.Bool("session-helper", false, "run interactive user-session helper (Windows)")
	ipcAddr := flag.String("ipc-addr", "", "loopback IPC address for interactive session helper")
	repair := flag.Bool("repair", false, "repair or upgrade an existing installation in place")
	desktopMode := flag.Bool("desktop", false, "run foreground interactive desktop session without installing the service")
	headlessMode := flag.Bool("headless", false, "force headless server mode (disable screen, screenshots, and GUI activity logging)")
	lockOverlay := flag.Bool("lock-overlay", false, "internal macOS lock screen & input helper")
	demoViewer := flag.Bool("demo-viewer", false, "internal macOS demo screen cast viewer")
	mediaHost := flag.String("media-host", "", "internal native managed media player host")
	enrollCode := flag.String("code", "", "one-time group code (or set NODUNO_CODE); enrollment is remembered afterwards")
	flag.Parse()
	if *headlessMode {
		screen.SetForceHeadless(true)
	}
	if *mediaHost != "" {
		runMediaHost(*mediaHost)
		return
	}
	if exe, err := os.Executable(); err == nil {
		if emb, ok := deployment.ReadEmbeddedConfig(exe); ok {
			if cfgServer == "" {
				cfgServer = emb.Server
			}
			if cfgToken == "" {
				cfgToken = emb.Token
			}
			if cfgVersion == "" {
				cfgVersion = emb.Version
			}
			if cfgProfileID == 0 {
				cfgProfileID = emb.ProfileID
			}
			if cfgProfileVersion == 0 {
				cfgProfileVersion = emb.ProfileVersion
			}
			if cfgInstallID == "" {
				cfgInstallID = emb.InstallID
			}
		}
	}
	if cfgVersion == "" {
		cfgVersion = buildinfo.Current()
	}
	if *probe {
		if cfgVersion == "" {
			log.Fatal("missing release version")
		}
		return
	}
	if *sessionHelper {
		runSessionHelper(*ipcAddr)
		return
	}
	if *lockOverlay {
		runDarwinLockOverlay()
		return
	}
	if *demoViewer {
		runDarwinDemoViewer()
		return
	}
	if *setupPerms {
		requestPlatformPermissions()
		return
	}
	if *uninstall {
		if !*userMode {
			if handled, err := deployment.Elevate(); handled {
				if err != nil {
					log.Fatal(err)
				}
				return
			}
		}
		inst := *instanceID
		if inst == "" && cfgServer != "" {
			inst, _ = deployment.ResolveInstance(cfgServer, *userMode)
		}
		rep := deployment.UninstallInstance(inst, *userMode)
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(out))
		return
	}
	if *serviceMode {
		if err := deployment.RunWithInstance(*instanceID, *userMode); err != nil {
			log.Fatal(err)
		}
		return
	}
	if desktopLaunch(runtime.GOOS, cfgToken, *desktopMode, *install, *worker, *userMode) {
		runDesktop()
		return
	}
	if *install || (cfgToken != "" && !*worker) {

		if !*userMode && os.Geteuid() != 0 {
			requestPlatformPermissions()
		}
		if !*userMode {
			if handled, err := deployment.Elevate(); handled {
				if err != nil {
					log.Fatal(err)
				}
				return
			}
		}
		if cfgServer == "" || cfgToken == "" {
			log.Fatal("Use a group-specific installer")
		}
		inst, root := deployment.ResolveInstance(cfgServer, *userMode)
		if _, err := os.Stat(filepath.Join(root, "config.json")); err == nil {
			if *repair || cfgToken != "" {
				log.Print("Existing installation for this server detected; upgrading/repairing in place…")
				_ = deployment.UninstallInstance(inst, *userMode)
			} else {
				log.Fatal("Agent already installed (pass -repair to upgrade/repair)")
			}
		}
		if err := deployment.InstallWithMode(deployment.Config{
			Server:         cfgServer,
			Bootstrap:      cfgToken,
			UID:            protocol.NewID(),
			ProfileID:      cfgProfileID,
			ProfileVersion: cfgProfileVersion,
			InstallID:      cfgInstallID,
		}, *userMode); err != nil {
			log.Fatal(err)
		}
		log.Print("Noduno installed and started")
		return
	}
	if *worker {
		if os.Getenv("GOGC") == "" {
			debug.SetGCPercent(50)
		}
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(64 << 20)
		}
		go cleanupStaleTempFiles()
		go lock.ResetOnStartup()
		var config deployment.Config
		if err := deployment.Read(*configPath, &config); err != nil {
			log.Fatal(err)
		}
		if config.Server != "" {
			cfgServer = config.Server
		}
		healthPath = *health
		leasePath := filepath.Join(filepath.Dir(*configPath), "supervisor.lease")
		go func() {
			t := time.NewTicker(5 * time.Second)
			defer t.Stop()
			for range t.C {
				stat, err := os.Stat(leasePath)
				identity, _ := os.ReadFile(leasePath)
				if err != nil || string(identity) != *lease || time.Since(stat.ModTime()) > 15*time.Second {
					log.Fatal("Supervisor lease expired")
				}
			}
		}()
		c := client.Client{Server: config.Server, Token: config.Token}
		info, err := machineInfo()
		if err != nil {
			log.Fatal(err)
		}
		info.UID = config.UID
		info.Version = cfgVersion
		info.ProfileID = config.ProfileID
		info.ProfileVersion = config.ProfileVersion
		info.InstallID = config.InstallID
		if info.InstallID == "" {
			info.InstallID = config.UID
		}
		for {
			err := c.Do("POST", "/agent/machine", info, nil)
			if err == nil {
				break
			}
			if err == client.Unauthorized {
				log.Fatal(err)
			}
			log.Printf("Waiting for API: %v", err)
			time.Sleep(5 * time.Second)
		}
		startSessionManager()
		startPresence(c)
		activity.Start(c, config.ProfileID, config.ProfileVersion)
		report := inventory()
		report.Audio = audioState(true)
		reportLoop(c, report, false)
		return
	}
	info, err := machineInfo()
	if err != nil {
		log.Fatal(err)
	}
	report := inventory()
	info.InstallID = cfgInstallID
	report.Audio = audioState(!*once)
	preview, _ := json.MarshalIndent(report, "", "  ")
	fmt.Printf("Share %+v and the following inventory with %s\n%s\n", info, *server, preview)
	c := client.Client{Server: *server}
	if cached := loadCachedToken(*server); cached != "" && *enrollCode == "" {
		c.Token = cached
		switch err := c.Do("POST", "/heartbeat", nil, nil); err {
		case nil:
			log.Printf("Using saved enrollment for %s", *server)
		case client.Unauthorized:
			log.Print("Saved enrollment was rejected. A new enrollment key is required.")
			c.Token = ""
		default:
			log.Fatal(err)
		}
	}
	codeText := *enrollCode
	if codeText == "" {
		codeText = os.Getenv("NODUNO_CODE")
	}
	for c.Token == "" {
		if codeText == "" {
			fmt.Print("Enter one-time group code: ")
			code, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				log.Fatal(err)
			}
			codeText = string(code)
		}
		c.Token = codeText
		var token string
		if err = c.Do("POST", "/enroll", info, &token); err != nil {
			if err == client.Unauthorized {
				log.Print("Enrollment key was rejected. Enter a new key.")
				c.Token = ""
				codeText = ""
				continue
			}
			log.Fatal(err)
		}
		if token == "" {
			log.Fatal("Enrollment returned an empty device token")
		}
		c.Token = token
		saveCachedToken(*server, token)
	}
	if !*once {
		go lock.ResetOnStartup()
		startSessionManager()
		startPresence(c)
		activity.Start(c, 0, 0)
		log.Print("Enrolled. Ctrl+C stops reporting.")
	}
	reportLoop(c, report, *once)
}

func desktopLaunch(goos, groupToken string, desktopMode, install, worker, userMode bool) bool {
	return goos == "windows" && desktopMode && groupToken != "" && !install && !worker && !userMode
}

func startPresence(c client.Client) {
	go sessionLoop(c)
	go func() {
		backoff := transport.NewBackoff(500*time.Millisecond, 30*time.Second)
		for {
			err := c.PresenceWithStatus(func(connected bool) {
				presenceHealthy.Store(connected)
				if connected {
					backoff.Reset()
				}
			})
			if err == client.Unauthorized {
				log.Fatal(err)
			}
			transport.Global.RecordReconnect()
			delay := backoff.Next()
			log.Printf("Presence disconnected (%v). Reconnecting in %v…", err, delay.Round(time.Millisecond))
			time.Sleep(delay)
		}
	}()
}
