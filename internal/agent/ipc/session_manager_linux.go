//go:build linux

package ipc

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"noduno/pkg/protocol"
)

type LinuxGUISession struct {
	ID                        string
	UID                       uint32
	GID                       uint32
	Username                  string
	HomeDir                   string
	Class                     string
	Type                      string
	State                     string
	Active                    bool
	Display                   string
	XAuthority                string
	RuntimeDir                string
	WaylandDisplay            string
	HyprlandInstanceSignature string
	SwaySock                  string
}

func StartSessionManager() {}

func runSessionHelper(string) {}

func queryLinuxSessions() []LinuxGUISession {
	out, err := exec.Command("loginctl", "list-sessions", "--no-legend", "--no-pager").Output()
	if err != nil {
		return nil
	}
	var sessions []LinuxGUISession
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		sid := fields[0]
		propOut, err := exec.Command("loginctl", "show-session", sid,
			"-p", "User", "-p", "Name", "-p", "Class", "-p", "Type",
			"-p", "State", "-p", "Active", "-p", "Display", "--value").Output()
		if err != nil {
			continue
		}
		vals := strings.Split(strings.TrimRight(string(propOut), "\n"), "\n")
		if len(vals) < 7 {
			continue
		}
		uid64, _ := strconv.ParseUint(strings.TrimSpace(vals[0]), 10, 32)
		s := LinuxGUISession{
			ID:       sid,
			UID:      uint32(uid64),
			Username: strings.TrimSpace(vals[1]),
			Class:    strings.TrimSpace(vals[2]),
			Type:     strings.TrimSpace(vals[3]),
			State:    strings.TrimSpace(vals[4]),
			Active:   strings.EqualFold(strings.TrimSpace(vals[5]), "yes"),
			Display:  strings.TrimSpace(vals[6]),
		}
		if s.UID > 0 {
			if u, err := user.LookupId(strconv.FormatUint(uint64(s.UID), 10)); err == nil {
				if g, gerr := strconv.ParseUint(u.Gid, 10, 32); gerr == nil {
					s.GID = uint32(g)
				}
				s.HomeDir = u.HomeDir
			}
			rd := "/run/user/" + strconv.FormatUint(uint64(s.UID), 10)
			if st, err := os.Stat(rd); err == nil && st.IsDir() {
				s.RuntimeDir = rd
				if ws, _ := filepath.Glob(filepath.Join(rd, "wayland-*")); len(ws) > 0 {
					for _, w := range ws {
						if !strings.HasSuffix(w, ".lock") {
							s.WaylandDisplay = filepath.Base(w)
							break
						}
					}
				}
				if hds, _ := filepath.Glob(filepath.Join(rd, "hypr", "*")); len(hds) > 0 {
					for _, hd := range hds {
						if st, err := os.Stat(hd); err == nil && st.IsDir() {
							s.HyprlandInstanceSignature = filepath.Base(hd)
							break
						}
					}
				}
				if sws, _ := filepath.Glob(filepath.Join(rd, "sway-ipc.*.sock")); len(sws) > 0 {
					s.SwaySock = sws[0]
				}
			}
		}
		if s.Display == "" && s.Type == "x11" {
			s.Display = detectX11Display()
		}
		s.XAuthority = findLinuxXAuthority(s)
		sessions = append(sessions, s)
	}
	return sessions
}

func detectX11Display() string {
	if socks, err := filepath.Glob("/tmp/.X11-unix/X*"); err == nil && len(socks) > 0 {
		num := strings.TrimPrefix(filepath.Base(socks[0]), "X")
		if num != "" {
			return ":" + num
		}
	}
	return ""
}

func findLinuxXAuthority(s LinuxGUISession) string {
	// 1. Universal discovery from any running X server's `-auth <file>` argument in /proc.
	if p := discoverXAuthFromProc(s.Display); p != "" {
		return p
	}
	// 2. Universal discovery from any running process's XAUTHORITY environment variable.
	if p := discoverEnvFromProc(s.UID, "XAUTHORITY"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// 3. Standard user locations.
	var candidates []string
	if s.RuntimeDir != "" {
		candidates = append(candidates, filepath.Join(s.RuntimeDir, "Xauthority"))
	}
	if s.HomeDir != "" {
		candidates = append(candidates, filepath.Join(s.HomeDir, ".Xauthority"))
	} else if s.Username != "" {
		if u, err := user.Lookup(s.Username); err == nil && u.HomeDir != "" {
			candidates = append(candidates, filepath.Join(u.HomeDir, ".Xauthority"))
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// discoverXAuthFromProc inspects /proc/*/cmdline for any X server (Xorg, Xwayland, X, etc.)
// launched with `-auth <path>`, working universally across all display managers and startx.
func discoverXAuthFromProc(wantDisplay string) string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	fallback := ""
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(ent.Name()); err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		args := strings.Split(string(raw), "\x00")
		if len(args) < 3 {
			continue
		}
		authPath := ""
		procDisp := ""
		for i := 1; i < len(args); i++ {
			if args[i] == "-auth" && i+1 < len(args) {
				authPath = args[i+1]
				i++
			} else if strings.HasPrefix(args[i], ":") && len(args[i]) <= 6 {
				procDisp = args[i]
			}
		}
		if authPath == "" {
			continue
		}
		st, err := os.Stat(authPath)
		if err != nil || st.IsDir() {
			continue
		}
		if wantDisplay != "" && procDisp == wantDisplay {
			return authPath
		}
		if fallback == "" {
			fallback = authPath
		}
	}
	return fallback
}

// discoverEnvFromProc reads /proc/*/environ to find an environment variable from a live
// process (matching wantUID when > 0, or any GUI process when 0).
func discoverEnvFromProc(wantUID uint32, key string) string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	prefix := key + "="
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(ent.Name()); err != nil {
			continue
		}
		if wantUID > 0 {
			if info, err := ent.Info(); err == nil {
				if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid != wantUID {
					continue
				}
			}
		}
		raw, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "environ"))
		if err != nil || len(raw) == 0 {
			continue
		}
		for _, kv := range strings.Split(string(raw), "\x00") {
			if strings.HasPrefix(kv, prefix) && len(kv) > len(prefix) {
				return kv[len(prefix):]
			}
		}
	}
	return ""
}

func isRootOnlyFile(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	// Owned by root and not world-readable (e.g. 0600 Xauthority created by a display manager).
	return sys.Uid == 0 && st.Mode().Perm()&0o004 == 0
}

func fallbackGUISession() (LinuxGUISession, bool) {
	// Discover Wayland sockets (including greeters like gdm, sddm, greetd) when loginctl is unavailable or incomplete.
	if dirs, _ := filepath.Glob("/run/user/[0-9]*"); len(dirs) > 0 {
		for _, rd := range dirs {
			ws, _ := filepath.Glob(filepath.Join(rd, "wayland-*"))
			for _, w := range ws {
				if strings.HasSuffix(w, ".lock") {
					continue
				}
				uid64, err := strconv.ParseUint(filepath.Base(rd), 10, 32)
				if err != nil {
					continue
				}
				s := LinuxGUISession{
					UID:            uint32(uid64),
					Type:           "wayland",
					Active:         true,
					RuntimeDir:     rd,
					WaylandDisplay: filepath.Base(w),
					Display:        detectX11Display(),
				}
				if u, err := user.LookupId(filepath.Base(rd)); err == nil {
					s.Username = u.Username
					s.HomeDir = u.HomeDir
					if g, gerr := strconv.ParseUint(u.Gid, 10, 32); gerr == nil {
						s.GID = uint32(g)
					}
				}
				if hds, _ := filepath.Glob(filepath.Join(rd, "hypr", "*")); len(hds) > 0 {
					s.HyprlandInstanceSignature = filepath.Base(hds[0])
				}
				if sws, _ := filepath.Glob(filepath.Join(rd, "sway-ipc.*.sock")); len(sws) > 0 {
					s.SwaySock = sws[0]
				}
				s.XAuthority = findLinuxXAuthority(s)
				return s, true
			}
		}
	}
	if disp := detectX11Display(); disp != "" {
		s := LinuxGUISession{
			Type:    "x11",
			Active:  true,
			Display: disp,
		}
		s.XAuthority = findLinuxXAuthority(s)
		return s, true
	}
	return LinuxGUISession{}, false
}

func ActiveLinuxGUISession() (LinuxGUISession, bool) {
	sessions := queryLinuxSessions()

	// Prefer active user GUI session, then active greeter (GDM/SDDM/LightDM/greetd login screen).
	for _, wantClass := range []string{"user", "greeter"} {
		for _, s := range sessions {
			if s.Active && s.Class == wantClass && (s.Type == "x11" || s.Type == "wayland" || s.Display != "" || s.WaylandDisplay != "") {
				return s, true
			}
		}
	}
	// If no active GUI session was reported by loginctl, probe Wayland/X11 sockets directly.
	if s, ok := fallbackGUISession(); ok {
		return s, true
	}
	for _, s := range sessions {
		if s.Active {
			return s, true
		}
	}
	return LinuxGUISession{}, false
}

// LinuxUserCommand prepares a command to run inside the active Linux desktop user's
// session (UID/GID + Wayland/Hyprland/Sway/X11/PipeWire/PulseAudio environment).
func LinuxUserCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, name, args...)
	} else {
		cmd = exec.Command(name, args...)
	}
	sess, ok := ActiveLinuxGUISession()
	env := append([]string{}, os.Environ()...)
	setEnv := func(k, v string) {
		if v == "" {
			return
		}
		prefix := k + "="
		for i, kv := range env {
			if strings.HasPrefix(kv, prefix) {
				env[i] = prefix + v
				return
			}
		}
		env = append(env, prefix+v)
	}
	if ok {
		setEnv("DISPLAY", sess.Display)
		setEnv("XAUTHORITY", sess.XAuthority)
		setEnv("XDG_RUNTIME_DIR", sess.RuntimeDir)
		setEnv("WAYLAND_DISPLAY", sess.WaylandDisplay)
		setEnv("HYPRLAND_INSTANCE_SIGNATURE", sess.HyprlandInstanceSignature)
		setEnv("SWAYSOCK", sess.SwaySock)
		setEnv("HOME", sess.HomeDir)
		if sess.RuntimeDir != "" {
			setEnv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(sess.RuntimeDir, "bus"))
			setEnv("PULSE_RUNTIME_PATH", filepath.Join(sess.RuntimeDir, "pulse"))
		}
		// Drop to the session's UID/GID for Wayland/DBus/PipeWire sockets, unless
		// we only have a root-readable Xauthority file on an X11 session.
		rootOnlyXAuth := sess.WaylandDisplay == "" && isRootOnlyFile(sess.XAuthority)
		if os.Geteuid() == 0 && sess.UID > 0 && !rootOnlyXAuth {
			cmd.SysProcAttr = &syscall.SysProcAttr{
				Credential: &syscall.Credential{Uid: sess.UID, Gid: sess.GID},
			}
		}
	}
	cmd.Env = env
	return cmd
}

func CollectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	sessions := queryLinuxSessions()
	var out []protocol.UserSessionInfo
	activeUser := ""
	desktopReady := false
	for _, s := range sessions {
		state := s.State
		if s.Class == "greeter" && s.Active {
			state = "login_screen"
		}
		if s.Active {
			activeUser = s.Username
			if s.Display != "" || s.WaylandDisplay != "" {
				desktopReady = true
			}
		}
		sidNum, _ := strconv.ParseUint(s.ID, 10, 32)
		out = append(out, protocol.UserSessionInfo{
			SessionID:       uint32(sidNum),
			Username:        s.Username,
			State:           state,
			Active:          s.Active,
			HelperConnected: s.Active && (s.Display != "" || s.WaylandDisplay != ""),
		})
	}
	if len(out) == 0 {
		uname := ""
		if u, err := user.Current(); err == nil {
			uname = u.Username
		}
		activeUser = uname
		out = []protocol.UserSessionInfo{{
			SessionID:       uint32(os.Getuid()),
			Username:        uname,
			State:           "active",
			Active:          true,
			HelperConnected: os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "",
		}}
		desktopReady = out[0].HelperConnected
	}
	mode := "user_agent"
	if os.Geteuid() == 0 {
		mode = "system_daemon"
	}
	return out, &protocol.SessionHelperStatus{
		Mode:         mode,
		Connected:    desktopReady,
		Username:     activeUser,
		DesktopReady: desktopReady,
	}
}
