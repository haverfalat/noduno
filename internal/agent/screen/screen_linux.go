//go:build linux

package screen

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
		if !has("SWAYSOCK") && sess.SwaySock != "" {
			env = append(env, "SWAYSOCK="+sess.SwaySock)
		}
	}
	if !has("DISPLAY") {
		if socks, err := filepath.Glob("/tmp/.X11-unix/X*"); err == nil && len(socks) > 0 {
			num := strings.TrimPrefix(filepath.Base(socks[0]), "X")
			if num != "" {
				env = append(env, "DISPLAY=:"+num)
			}
		}
	}
	if !has("XAUTHORITY") {
		if matches, _ := filepath.Glob("/home/*/.Xauthority"); len(matches) > 0 {
			env = append(env, "XAUTHORITY="+matches[0])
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
		case "DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "WAYLAND_DISPLAY", "HYPRLAND_INSTANCE_SIGNATURE", "SWAYSOCK":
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
		if sess.SwaySock != "" {
			_ = os.Setenv("SWAYSOCK", sess.SwaySock)
		}
	}
}

func isWaylandSession() bool {
	if sess, ok := ipc.ActiveLinuxGUISession(); ok && (sess.Type == "wayland" || sess.WaylandDisplay != "") {
		return true
	}
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

func hasX11Display() bool {
	if sess, ok := ipc.ActiveLinuxGUISession(); ok && sess.Display != "" {
		return true
	}
	if os.Getenv("DISPLAY") != "" {
		return true
	}
	socks, err := filepath.Glob("/tmp/.X11-unix/X*")
	return err == nil && len(socks) > 0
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
	if hasLinuxFramebufferDisplay() {
		return false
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
	if im, ok := captureLinuxDisplay(d, scale); ok {
		return im, nil
	}
	return nil, fmt.Errorf("Linux screen capture failed (no Wayland/X11/framebuffer backend succeeded)")
}
