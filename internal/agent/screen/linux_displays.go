//go:build linux

package screen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kbinani/screenshot"
	"noduno/internal/agent/ipc"
)

type linuxDisplay struct {
	id, x, y, w, h int
	name           string
	primary        bool
}

func runLinuxCmdOutput(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return ipc.LinuxUserCommand(ctx, name, args...).Output()
}

func runLinuxCmd(timeout time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return ipc.LinuxUserCommand(ctx, name, args...).Run()
}

func queryHyprlandDisplays() []linuxDisplay {
	if _, err := exec.LookPath("hyprctl"); err != nil {
		return nil
	}
	out, err := runLinuxCmdOutput(2*time.Second, "hyprctl", "-j", "monitors")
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

func querySwayDisplays() []linuxDisplay {
	if _, err := exec.LookPath("swaymsg"); err != nil {
		return nil
	}
	out, err := runLinuxCmdOutput(2*time.Second, "swaymsg", "-t", "get_outputs")
	if err != nil || len(out) == 0 {
		return nil
	}
	var outs []struct {
		Name    string `json:"name"`
		Active  bool   `json:"active"`
		Focused bool   `json:"focused"`
		Rect    struct {
			X      int `json:"x"`
			Y      int `json:"y"`
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"rect"`
	}
	if json.Unmarshal(out, &outs) != nil {
		return nil
	}
	var list []linuxDisplay
	for _, o := range outs {
		if !o.Active || o.Rect.Width <= 0 || o.Rect.Height <= 0 {
			continue
		}
		list = append(list, linuxDisplay{
			id:      len(list) + 1,
			x:       o.Rect.X,
			y:       o.Rect.Y,
			w:       o.Rect.Width,
			h:       o.Rect.Height,
			name:    o.Name,
			primary: len(list) == 0 || o.Focused,
		})
	}
	return list
}

func queryWlrRandrDisplays() []linuxDisplay {
	if _, err := exec.LookPath("wlr-randr"); err != nil {
		return nil
	}
	out, err := runLinuxCmdOutput(2*time.Second, "wlr-randr", "--json")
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

func queryKScreenDisplays() []linuxDisplay {
	if _, err := exec.LookPath("kscreen-doctor"); err != nil {
		return nil
	}
	out, err := runLinuxCmdOutput(2*time.Second, "kscreen-doctor", "-j")
	if err != nil || len(out) == 0 {
		return nil
	}
	var doc struct {
		Outputs []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
			Primary bool   `json:"primary"`
			Pos     struct {
				X int `json:"x"`
				Y int `json:"y"`
			} `json:"pos"`
			Size struct {
				Width  int `json:"width"`
				Height int `json:"height"`
			} `json:"size"`
		} `json:"outputs"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return nil
	}
	var list []linuxDisplay
	for _, o := range doc.Outputs {
		if !o.Enabled || o.Size.Width <= 0 || o.Size.Height <= 0 {
			continue
		}
		list = append(list, linuxDisplay{
			id:      len(list) + 1,
			x:       o.Pos.X,
			y:       o.Pos.Y,
			w:       o.Size.Width,
			h:       o.Size.Height,
			name:    o.Name,
			primary: o.Primary || len(list) == 0,
		})
	}
	return list
}

func queryXrandrDisplays() []linuxDisplay {
	if _, err := exec.LookPath("xrandr"); err != nil {
		return nil
	}
	out, err := runLinuxCmdOutput(2*time.Second, "xrandr", "--query")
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

func queryDRMOrFBDisplays() []linuxDisplay {
	if raw, err := os.ReadFile("/sys/class/graphics/fb0/virtual_size"); err == nil {
		parts := strings.Split(strings.TrimSpace(string(raw)), ",")
		if len(parts) == 2 {
			w, _ := strconv.Atoi(parts[0])
			h, _ := strconv.Atoi(parts[1])
			if w > 0 && h > 0 {
				return []linuxDisplay{{id: 1, x: 0, y: 0, w: w, h: h, name: "fb0", primary: true}}
			}
		}
	}
	conns, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	var list []linuxDisplay
	for _, stPath := range conns {
		st, err := os.ReadFile(stPath)
		if err != nil || !strings.EqualFold(strings.TrimSpace(string(st)), "connected") {
			continue
		}
		dir := filepath.Dir(stPath)
		modesRaw, err := os.ReadFile(filepath.Join(dir, "modes"))
		if err != nil {
			continue
		}
		firstLine := strings.TrimSpace(strings.SplitN(string(modesRaw), "\n", 2)[0])
		wh := strings.SplitN(firstLine, "x", 2)
		if len(wh) != 2 {
			continue
		}
		w, _ := strconv.Atoi(wh[0])
		h, _ := strconv.Atoi(wh[1])
		if w > 0 && h > 0 {
			name := filepath.Base(dir)
			if idx := strings.IndexByte(name, '-'); idx >= 0 {
				name = name[idx+1:]
			}
			list = append(list, linuxDisplay{
				id:      len(list) + 1,
				x:       0,
				y:       0,
				w:       w,
				h:       h,
				name:    name,
				primary: len(list) == 0,
			})
		}
	}
	return list
}

func hasLinuxFramebufferDisplay() bool {
	if _, err := os.Stat("/dev/fb0"); err != nil {
		return false
	}
	conns, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	for _, stPath := range conns {
		if b, err := os.ReadFile(stPath); err == nil && bytes.EqualFold(bytes.TrimSpace(b), []byte("connected")) {
			return true
		}
	}
	return false
}

func queryLinuxDisplays() []linuxDisplay {
	applyLinuxGUIEnv()

	if isWaylandSession() {
		for _, fn := range []func() []linuxDisplay{
			queryHyprlandDisplays,
			querySwayDisplays,
			queryWlrRandrDisplays,
			queryKScreenDisplays,
		} {
			if list := fn(); len(list) > 0 {
				return list
			}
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

	if list := queryXrandrDisplays(); len(list) > 0 {
		return list
	}

	return queryDRMOrFBDisplays()
}
