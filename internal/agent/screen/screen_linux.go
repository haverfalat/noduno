//go:build linux

package screen

import (
	"bytes"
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
		case "DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "WAYLAND_DISPLAY":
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
	}
}

func linuxCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.Env = linuxGUIEnv()
	return c
}

type linuxDisplay struct {
	id, x, y, w, h int
	name           string
	primary        bool
}

func queryLinuxDisplays() []linuxDisplay {
	applyLinuxGUIEnv()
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

func CaptureDisplay(displayID int, scale float64) (image.Image, error) {
	if IsHeadless() {
		return nil, fmt.Errorf("headless server: no display attached")
	}
	ensureLinuxGUIEnv()
	d, ok := linuxDisplayByID(displayID)
	if !ok {
		return nil, fmt.Errorf("no display available")
	}

	if img, err := screenshot.CaptureRect(image.Rect(d.x, d.y, d.x+d.w, d.y+d.h)); err == nil && img != nil {
		return scaleLinuxImage(img, scale), nil
	}

	if _, err := exec.LookPath("grim"); err == nil {
		out, err := linuxCmd("grim", "-t", "png", "-l", "0", "-").Output()
		if err == nil && len(out) > 0 {
			if im, derr := png.Decode(bytes.NewReader(out)); derr == nil {
				return scaleLinuxImage(im, scale), nil
			}
		}
	}

	return nil, fmt.Errorf("Linux screen capture failed (check DISPLAY/XAUTHORITY or install grim on Wayland)")
}

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	d, ok := linuxDisplayByID(displayID)
	if !ok {
		return
	}
	x := strconv.Itoa(d.x + int(nx*float64(d.w)))
	y := strconv.Itoa(d.y + int(ny*float64(d.h)))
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
	out, err := linuxCmd("xclip", "-o", "-selection", "clipboard").Output()
	return string(out), err
}

func SetClipboardText(text string) error {
	cmd := linuxCmd("xclip", "-i", "-selection", "clipboard")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
