//go:build linux

package screen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kbinani/screenshot"
	xdraw "golang.org/x/image/draw"
	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

var (
	linuxEnvOnce     sync.Once
	linuxDispMu      sync.Mutex
	linuxDispCache   []linuxDisplay
	linuxDispCacheAt time.Time
	linuxCapMu       sync.Mutex
	linuxCapBufs     [2]*image.RGBA
	linuxCapSlot     int
)

func linuxGUIEnv() []string {
	env := os.Environ()
	has := func(k string) bool {
		prefix := k + "="
		for _, e := range env {
			if strings.HasPrefix(e, prefix) && len(e) > len(prefix) {
				return true
			}
		}
		return false
	}
	if sess, ok := ipc.ActiveLinuxGUISession(); ok {
		if !has("DISPLAY") && sess.Display != "" {
			env = append(env, "DISPLAY="+sess.Display)
		}
		if !has("XAUTHORITY") && sess.XAuthority != "" {
			env = append(env, "XAUTHORITY="+sess.XAuthority)
		}
		if !has("XDG_RUNTIME_DIR") && sess.RuntimeDir != "" {
			env = append(env, "XDG_RUNTIME_DIR="+sess.RuntimeDir)
		}
		if !has("WAYLAND_DISPLAY") && sess.WaylandDisplay != "" {
			env = append(env, "WAYLAND_DISPLAY="+sess.WaylandDisplay)
		}
		if !has("HYPRLAND_INSTANCE_SIGNATURE") && sess.HyprlandInstanceSignature != "" {
			env = append(env, "HYPRLAND_INSTANCE_SIGNATURE="+sess.HyprlandInstanceSignature)
		}
	}
	if !has("DISPLAY") {
		if socks, err := filepath.Glob("/tmp/.X11-unix/X*"); err == nil && len(socks) > 0 {
			num := strings.TrimPrefix(filepath.Base(socks[0]), "X")
			if num != "" {
				env = append(env, "DISPLAY=:"+num)
			}
		} else {
			env = append(env, "DISPLAY=:0")
		}
	}
	if !has("XAUTHORITY") {
		for _, pat := range []string{"/run/user/*/gdm/Xauthority", "/run/user/*/Xauthority", "/home/*/.Xauthority"} {
			if matches, _ := filepath.Glob(pat); len(matches) > 0 {
				env = append(env, "XAUTHORITY="+matches[0])
				break
			}
		}
	}
	if !has("XDG_RUNTIME_DIR") {
		if dirs, _ := filepath.Glob("/run/user/[0-9]*"); len(dirs) > 0 {
			env = append(env, "XDG_RUNTIME_DIR="+dirs[0])
			if !has("WAYLAND_DISPLAY") {
				if ws, _ := filepath.Glob(filepath.Join(dirs[0], "wayland-*")); len(ws) > 0 {
					for _, w := range ws {
						if !strings.HasSuffix(w, ".lock") {
							env = append(env, "WAYLAND_DISPLAY="+filepath.Base(w))
							break
						}
					}
				}
			}
		}
	}
	return env
}

func applyLinuxGUIEnv() {
	for _, kv := range linuxGUIEnv() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || v == "" {
			continue
		}
		switch k {
		case "DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "WAYLAND_DISPLAY", "HYPRLAND_INSTANCE_SIGNATURE":
			if os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
			}
		}
	}
	if sess, ok := ipc.ActiveLinuxGUISession(); ok {
		if sess.Display != "" {
			_ = os.Setenv("DISPLAY", sess.Display)
		}
		if sess.XAuthority != "" {
			_ = os.Setenv("XAUTHORITY", sess.XAuthority)
		}
		if sess.RuntimeDir != "" {
			_ = os.Setenv("XDG_RUNTIME_DIR", sess.RuntimeDir)
		}
		if sess.WaylandDisplay != "" {
			_ = os.Setenv("WAYLAND_DISPLAY", sess.WaylandDisplay)
		}
		if sess.HyprlandInstanceSignature != "" {
			_ = os.Setenv("HYPRLAND_INSTANCE_SIGNATURE", sess.HyprlandInstanceSignature)
		}
	}
}

func linuxCmd(name string, args ...string) *exec.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = cancel
	return ipc.LinuxUserCommand(ctx, name, args...)
}

func isWaylandSession() bool {
	if sess, ok := ipc.ActiveLinuxGUISession(); ok && (sess.Type == "wayland" || sess.WaylandDisplay != "") {
		return true
	}
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

type linuxDisplay struct {
	id, x, y, w, h int
	name           string
	primary        bool
}

func queryHyprlandDisplays() []linuxDisplay {
	if _, err := exec.LookPath("hyprctl"); err != nil {
		return nil
	}
	out, err := linuxCmd("hyprctl", "-j", "monitors").Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	var mons []struct {
		Name    string  `json:"name"`
		Width   int     `json:"width"`
		Height  int     `json:"height"`
		X       int     `json:"x"`
		Y       int     `json:"y"`
		Scale   float64 `json:"scale"`
		Focused bool    `json:"focused"`
	}
	if json.Unmarshal(out, &mons) != nil || len(mons) == 0 {
		return nil
	}
	list := make([]linuxDisplay, 0, len(mons))
	for i, m := range mons {
		w, h := m.Width, m.Height
		if m.Scale > 0 && m.Scale != 1 {
			w = int(float64(w) / m.Scale)
			h = int(float64(h) / m.Scale)
		}
		if w <= 0 || h <= 0 {
			continue
		}
		list = append(list, linuxDisplay{
			id:      len(list) + 1,
			x:       m.X,
			y:       m.Y,
			w:       w,
			h:       h,
			name:    m.Name,
			primary: i == 0 || m.Focused,
		})
	}
	return list
}

func queryWlrRandrDisplays() []linuxDisplay {
	if _, err := exec.LookPath("wlr-randr"); err != nil {
		return nil
	}
	out, err := linuxCmd("wlr-randr", "--json").Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	var mons []struct {
		Name     string `json:"name"`
		Enabled  bool   `json:"enabled"`
		Position struct {
			X int `json:"x"`
			Y int `json:"y"`
		} `json:"position"`
		Modes []struct {
			Width   int  `json:"width"`
			Height  int  `json:"height"`
			Current bool `json:"current"`
		} `json:"modes"`
	}
	if json.Unmarshal(out, &mons) != nil {
		return nil
	}
	var list []linuxDisplay
	for _, m := range mons {
		if !m.Enabled {
			continue
		}
		w, h := 0, 0
		for _, mode := range m.Modes {
			if mode.Current {
				w, h = mode.Width, mode.Height
				break
			}
		}
		if w <= 0 || h <= 0 {
			continue
		}
		list = append(list, linuxDisplay{
			id:      len(list) + 1,
			x:       m.Position.X,
			y:       m.Position.Y,
			w:       w,
			h:       h,
			name:    m.Name,
			primary: len(list) == 0,
		})
	}
	return list
}

func queryLinuxDisplays() []linuxDisplay {
	applyLinuxGUIEnv()

	if isWaylandSession() {
		if list := queryHyprlandDisplays(); len(list) > 0 {
			return list
		}
		if list := queryWlrRandrDisplays(); len(list) > 0 {
			return list
		}
	}

	if n := screenshot.NumActiveDisplays(); n > 0 {
		list := make([]linuxDisplay, 0, n)
		for i := 0; i < n; i++ {
			b := screenshot.GetDisplayBounds(i)
			if b.Dx() > 0 && b.Dy() > 0 {
				list = append(list, linuxDisplay{
					id:      len(list) + 1,
					x:       b.Min.X,
					y:       b.Min.Y,
					w:       b.Dx(),
					h:       b.Dy(),
					name:    fmt.Sprintf("Display %d", i+1),
					primary: i == 0,
				})
			}
		}
		if len(list) > 0 {
			return list
		}
	}

	out, err := linuxCmd("xrandr", "--query").Output()
	if err != nil {
		return nil
	}
	var list []linuxDisplay
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, " connected") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		primary := strings.Contains(line, " primary ")
		for _, f := range fields {
			if strings.Contains(f, "x") && strings.Contains(f, "+") {
				parts := strings.Split(f, "+")
				wh := strings.Split(parts[0], "x")
				if len(wh) == 2 && len(parts) >= 3 {
					w, _ := strconv.Atoi(wh[0])
					h, _ := strconv.Atoi(wh[1])
					x, _ := strconv.Atoi(parts[1])
					y, _ := strconv.Atoi(parts[2])
					if w > 0 && h > 0 {
						list = append(list, linuxDisplay{id: len(list) + 1, x: x, y: y, w: w, h: h, name: fields[0], primary: primary})
						break
					}
				}
			}
		}
	}
	return list
}

func platformIsHeadless() bool {
	if sess, ok := ipc.ActiveLinuxGUISession(); ok && (sess.Display != "" || sess.WaylandDisplay != "") {
		return false
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return false
	}
	if socks, err := filepath.Glob("/tmp/.X11-unix/X*"); err == nil && len(socks) > 0 {
		return false
	}
	if ws, err := filepath.Glob("/run/user/*/wayland-*"); err == nil {
		for _, w := range ws {
			if !strings.HasSuffix(w, ".lock") {
				return false
			}
		}
	}
	return true
}

func screenInputTrusted() bool { return true }

func ensureLinuxGUIEnv() {
	linuxEnvOnce.Do(applyLinuxGUIEnv)
}

func queryLinuxDisplaysCached() []linuxDisplay {
	linuxDispMu.Lock()
	if len(linuxDispCache) > 0 && time.Since(linuxDispCacheAt) < 2*time.Second {
		cached := linuxDispCache
		linuxDispMu.Unlock()
		return cached
	}
	linuxDispMu.Unlock()

	list := queryLinuxDisplays()
	linuxDispMu.Lock()
	linuxDispCache = list
	linuxDispCacheAt = time.Now()
	linuxDispMu.Unlock()
	return list
}

func ListDisplays() []protocol.Display {
	raw := queryLinuxDisplays()
	linuxDispMu.Lock()
	linuxDispCache = raw
	linuxDispCacheAt = time.Now()
	linuxDispMu.Unlock()
	out := make([]protocol.Display, 0, len(raw))
	for _, d := range raw {
		out = append(out, protocol.Display{ID: d.id, Name: d.name, Width: d.w, Height: d.h, X: d.x, Y: d.y, Primary: d.primary})
	}
	return out
}

func linuxDisplayByID(id int) (linuxDisplay, bool) {
	raw := queryLinuxDisplaysCached()
	if len(raw) == 0 {
		return linuxDisplay{}, false
	}
	for _, d := range raw {
		if d.id == id || (id == 0 && d.primary) {
			return d, true
		}
	}
	return raw[0], true
}

func nextLinuxCapRGBA(w, h int) *image.RGBA {
	linuxCapMu.Lock()
	defer linuxCapMu.Unlock()
	linuxCapSlot ^= 1
	img := linuxCapBufs[linuxCapSlot]
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		linuxCapBufs[linuxCapSlot] = img
	}
	return img
}

func scaleLinuxImage(src image.Image, scale float64) image.Image {
	if scale <= 0 || scale >= 0.99 {
		return src
	}
	b := src.Bounds()
	w := max(1, int(float64(b.Dx())*scale))
	h := max(1, int(float64(b.Dy())*scale))
	dst := nextLinuxCapRGBA(w, h)
	xdraw.NearestNeighbor.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
	return dst
}

func captureWithGrim(d linuxDisplay, scale float64) (image.Image, bool) {
	if _, err := exec.LookPath("grim"); err != nil {
		return nil, false
	}
	args := []string{"-t", "png", "-l", "0"}
	if d.name != "" && !strings.HasPrefix(d.name, "Display ") {
		args = append(args, "-o", d.name)
	}
	args = append(args, "-")
	out, err := linuxCmd("grim", args...).Output()
	if err != nil || len(out) == 0 {
		out, err = linuxCmd("grim", "-t", "png", "-l", "0", "-").Output()
		if err != nil || len(out) == 0 {
			return nil, false
		}
	}
	im, derr := png.Decode(bytes.NewReader(out))
	if derr != nil {
		return nil, false
	}
	return scaleLinuxImage(im, scale), true
}

func CaptureDisplay(displayID int, scale float64) (image.Image, error) {
	if IsHeadless() {
		return nil, fmt.Errorf("headless server: no display attached")
	}
	ensureLinuxGUIEnv()
	d, ok := linuxDisplayByID(displayID)
	if !ok {
		return nil, fmt.Errorf("no display available")
	}

	// On Wayland / Hyprland, prefer grim before XWayland (which often returns blank frames).
	if isWaylandSession() {
		if im, ok := captureWithGrim(d, scale); ok {
			return im, nil
		}
	}

	if img, err := screenshot.CaptureRect(image.Rect(d.x, d.y, d.x+d.w, d.y+d.h)); err == nil && img != nil {
		return scaleLinuxImage(img, scale), nil
	}

	if im, ok := captureWithGrim(d, scale); ok {
		return im, nil
	}

	return nil, fmt.Errorf("Linux screen capture failed (install grim on Wayland/Hyprland or check DISPLAY/XAUTHORITY on X11)")
}

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	d, ok := linuxDisplayByID(displayID)
	if !ok {
		return
	}
	px := d.x + int(nx*float64(d.w))
	py := d.y + int(ny*float64(d.h))
	x := strconv.Itoa(px)
	y := strconv.Itoa(py)

	if isWaylandSession() {
		if _, err := exec.LookPath("ydotool"); err == nil {
			_ = linuxCmd("ydotool", "mousemove", "--absolute", "-x", x, "-y", y).Run()
			btnCode := "0xC0" // left click
			downCode, upCode := "0x40", "0x80"
			if button == "right" {
				btnCode, downCode, upCode = "0xC1", "0x41", "0x81"
			} else if button == "middle" {
				btnCode, downCode, upCode = "0xC2", "0x42", "0x82"
			}
			switch action {
			case "down":
				_ = linuxCmd("ydotool", "click", downCode).Run()
			case "up":
				_ = linuxCmd("ydotool", "click", upCode).Run()
			case "click":
				_ = linuxCmd("ydotool", "click", btnCode).Run()
			case "dblclick":
				_ = linuxCmd("ydotool", "click", "--repeat", "2", btnCode).Run()
			}
			return
		}
		if _, err := exec.LookPath("hyprctl"); err == nil && action == "move" {
			_ = linuxCmd("hyprctl", "dispatch", "movecursor", x, y).Run()
			return
		}
	}

	btn := "1"
	if button == "right" {
		btn = "3"
	} else if button == "middle" {
		btn = "2"
	}
	switch action {
	case "move":
		_ = linuxCmd("xdotool", "mousemove", x, y).Run()
	case "down":
		_ = linuxCmd("xdotool", "mousemove", x, y, "mousedown", btn).Run()
	case "up":
		_ = linuxCmd("xdotool", "mousemove", x, y, "mouseup", btn).Run()
	case "click":
		_ = linuxCmd("xdotool", "mousemove", x, y, "click", btn).Run()
	case "dblclick":
		_ = linuxCmd("xdotool", "mousemove", x, y, "click", "--repeat", "2", btn).Run()
	}
}

func screenScroll(_ int, _, _, _, dy float64) {
	if isWaylandSession() {
		if _, err := exec.LookPath("ydotool"); err == nil {
			step := "1"
			if dy < 0 {
				step = "-1"
			}
			_ = linuxCmd("ydotool", "mousemove", "--wheel", "-y", step).Run()
			return
		}
	}
	if dy > 0 {
		_ = linuxCmd("xdotool", "click", "4").Run()
	} else if dy < 0 {
		_ = linuxCmd("xdotool", "click", "5").Run()
	}
}

func x11KeyName(k string) string {
	switch k {
	case "LeftShift":
		return "Shift_L"
	case "RightShift":
		return "Shift_R"
	case "LeftControl":
		return "Control_L"
	case "RightControl":
		return "Control_R"
	case "LeftAlt":
		return "Alt_L"
	case "RightAlt":
		return "Alt_R"
	case "LeftSuper", "Win":
		return "Super_L"
	case "RightSuper":
		return "Super_R"
	}
	return k
}

func screenKey(action, key, text string, mods []string) {
	if isWaylandSession() {
		if action == "char" && text != "" {
			if _, err := exec.LookPath("wtype"); err == nil {
				_ = linuxCmd("wtype", text).Run()
				return
			}
			if _, err := exec.LookPath("ydotool"); err == nil {
				_ = linuxCmd("ydotool", "type", text).Run()
				return
			}
		}
	}
	if action == "char" && text != "" {
		_ = linuxCmd("xdotool", "type", "--clearmodifiers", text).Run()
		return
	}
	k := x11KeyName(key)
	if len(mods) > 0 && action == "key" {
		var parts []string
		for _, m := range mods {
			switch strings.ToLower(m) {
			case "shift":
				parts = append(parts, "shift")
			case "ctrl", "control":
				parts = append(parts, "ctrl")
			case "alt", "option":
				parts = append(parts, "alt")
			case "super", "win", "cmd", "meta":
				parts = append(parts, "super")
			}
		}
		parts = append(parts, k)
		_ = linuxCmd("xdotool", "key", strings.Join(parts, "+")).Run()
		return
	}
	switch action {
	case "key_down":
		_ = linuxCmd("xdotool", "keydown", k).Run()
	case "key_up":
		_ = linuxCmd("xdotool", "keyup", k).Run()
	case "key":
		_ = linuxCmd("xdotool", "key", k).Run()
	}
}

func GetClipboardText() string { text, _ := ReadClipboardText(); return text }
func ReadClipboardText() (string, error) {
	if isWaylandSession() {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			out, err := linuxCmd("wl-paste", "--no-newline").Output()
			return string(out), err
		}
	}
	out, err := linuxCmd("xclip", "-o", "-selection", "clipboard").Output()
	return string(out), err
}

func SetClipboardText(text string) error {
	if isWaylandSession() {
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd := linuxCmd("wl-copy")
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run()
		}
	}
	cmd := linuxCmd("xclip", "-i", "-selection", "clipboard")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
