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
			}
		}
		s.XAuthority = findLinuxXAuthority(s)
		sessions = append(sessions, s)
	}
	return sessions
}

func findLinuxXAuthority(s LinuxGUISession) string {
	candidates := []string{}
	if s.RuntimeDir != "" {
		candidates = append(candidates,
			filepath.Join(s.RuntimeDir, "gdm", "Xauthority"),
			filepath.Join(s.RuntimeDir, "Xauthority"),
		)
	}
	if s.Display != "" {
		candidates = append(candidates, filepath.Join("/var/run/lightdm/root", s.Display))
	}
	if s.Username != "" {
		if u, err := user.Lookup(s.Username); err == nil && u.HomeDir != "" {
			candidates = append(candidates, filepath.Join(u.HomeDir, ".Xauthority"))
		}
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	for _, pat := range []string{"/var/run/sddm/*", "/run/user/*/gdm/Xauthority", "/run/user/*/Xauthority"} {
		if matches, _ := filepath.Glob(pat); len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

func ActiveLinuxGUISession() (LinuxGUISession, bool) {
	sessions := queryLinuxSessions()

	for _, wantClass := range []string{"user", "greeter"} {
		for _, s := range sessions {
			if s.Active && s.Class == wantClass && (s.Type == "x11" || s.Type == "wayland" || s.Display != "" || s.WaylandDisplay != "") {
				return s, true
			}
		}
	}
	for _, s := range sessions {
		if s.Active {
			return s, true
		}
	}
	return LinuxGUISession{}, false
}

// LinuxUserCommand prepares a command to run inside the active Linux desktop user's
// session (UID/GID + Wayland/Hyprland/X11/PipeWire/PulseAudio environment).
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
		setEnv("HOME", sess.HomeDir)
		if sess.RuntimeDir != "" {
			setEnv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(sess.RuntimeDir, "bus"))
			setEnv("PULSE_RUNTIME_PATH", filepath.Join(sess.RuntimeDir, "pulse"))
		}
		if os.Geteuid() == 0 && sess.UID > 0 {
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
