//go:build linux

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"noduno/internal/protocol"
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
	if sess, ok := activeLinuxGUISession(); ok {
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
	out, err := linuxCmd("xrandr", "--query").Output()
	if err != nil {
		return []linuxDisplay{{id: 1, name: "Default", w: 1280, h: 720, primary: true}}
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
	if len(list) == 0 {
		list = append(list, linuxDisplay{id: 1, name: "Default", w: 1280, h: 720, primary: true})
	}
	return list
}

func screenInputTrusted() bool { return true }

func listDisplays() []protocol.Display {
	raw := queryLinuxDisplays()
	out := make([]protocol.Display, 0, len(raw))
	for _, d := range raw {
		out = append(out, protocol.Display{ID: d.id, Name: d.name, Width: d.w, Height: d.h, Primary: d.primary})
	}
	return out
}

func linuxDisplayByID(id int) linuxDisplay {
	raw := queryLinuxDisplays()
	for _, d := range raw {
		if d.id == id || (id == 0 && d.primary) {
			return d
		}
	}
	return raw[0]
}

func captureDisplay(displayID int, scale float64) (image.Image, error) {
	d := linuxDisplayByID(displayID)
	crop := fmt.Sprintf("%dx%d+%d+%d", d.w, d.h, d.x, d.y)
	w, h := max(1, int(float64(d.w)*scale)), max(1, int(float64(d.h)*scale))

	// 1. Try ImageMagick import with +repage and explicit GUI env.
	if _, err := exec.LookPath("import"); err == nil {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		cmd := linuxCmd("import", "-window", "root", "-crop", crop, "+repage", "-resize", fmt.Sprintf("%dx%d!", w, h), "-depth", "8", "rgba:-")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		pipe, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			_, rerr := io.ReadFull(pipe, img.Pix)
			pipe.Close()
			werr := cmd.Wait()
			if rerr == nil && werr == nil {
				return img, nil
			}
		}
	}

	// 2. Fallback to maim / scrot (X11) or grim (Wayland) PNG capture.
	for _, tool := range []struct {
		bin  string
		args []string
	}{
		{"maim", []string{"-g", crop, "-u", "-f", "png"}},
		{"grim", []string{"-t", "png", "-"}},
		{"scrot", []string{"-z", "-o", "/dev/stdout"}},
	} {
		if _, err := exec.LookPath(tool.bin); err != nil {
			continue
		}
		out, err := linuxCmd(tool.bin, tool.args...).Output()
		if err == nil && len(out) > 0 {
			if im, derr := png.Decode(bytes.NewReader(out)); derr == nil {
				return im, nil
			}
		}
	}

	return nil, fmt.Errorf("Linux screen capture failed (check DISPLAY/XAUTHORITY or install imagemagick/maim/scrot/grim)")
}

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	d := linuxDisplayByID(displayID)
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
		_ = exec.Command("xdotool", "click", "5").Run()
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
		_ = exec.Command("xdotool", "type", "--clearmodifiers", text).Run()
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
		_ = exec.Command("xdotool", "key", strings.Join(parts, "+")).Run()
		return
	}
	switch action {
	case "key_down":
		_ = exec.Command("xdotool", "keydown", k).Run()
	case "key_up":
		_ = exec.Command("xdotool", "keyup", k).Run()
	case "key":
		_ = exec.Command("xdotool", "key", k).Run()
	}
}

func getClipboardText() string {
	out, err := exec.Command("xclip", "-o", "-selection", "clipboard").Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func setClipboardText(text string) error {
	cmd := exec.Command("xclip", "-i", "-selection", "clipboard")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
