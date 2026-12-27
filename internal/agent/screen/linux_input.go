//go:build linux

package screen

import (
	"os/exec"
	"strconv"
	"strings"
	"time"

	"noduno/internal/agent/ipc"
)

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	d, ok := linuxDisplayByID(displayID)
	if !ok {
		return
	}
	px := d.x + int(nx*float64(d.w))
	py := d.y + int(ny*float64(d.h))
	x := strconv.Itoa(px)
	y := strconv.Itoa(py)

	if isWaylandSession() || !hasX11Display() {
		if ydotoolMouse(action, x, y, button) {
			return
		}
		if _, err := exec.LookPath("hyprctl"); err == nil && action == "move" {
			_ = runLinuxCmd(2*time.Second, "hyprctl", "dispatch", "movecursor", x, y)
			return
		}
	}

	if xdotoolMouse(action, x, y, button) {
		return
	}
	_ = ydotoolMouse(action, x, y, button)
}

func ydotoolMouse(action, x, y, button string) bool {
	if _, err := exec.LookPath("ydotool"); err != nil {
		return false
	}
	_ = runLinuxCmd(2*time.Second, "ydotool", "mousemove", "--absolute", "-x", x, "-y", y)
	btnCode := "0xC0"
	downCode, upCode := "0x40", "0x80"
	if button == "right" {
		btnCode, downCode, upCode = "0xC1", "0x41", "0x81"
	} else if button == "middle" {
		btnCode, downCode, upCode = "0xC2", "0x42", "0x82"
	}
	switch action {
	case "down":
		_ = runLinuxCmd(2*time.Second, "ydotool", "click", downCode)
	case "up":
		_ = runLinuxCmd(2*time.Second, "ydotool", "click", upCode)
	case "click":
		_ = runLinuxCmd(2*time.Second, "ydotool", "click", btnCode)
	case "dblclick":
		_ = runLinuxCmd(2*time.Second, "ydotool", "click", "--repeat", "2", btnCode)
	}
	return true
}

func xdotoolMouse(action, x, y, button string) bool {
	if _, err := exec.LookPath("xdotool"); err != nil {
		return false
	}
	btn := "1"
	if button == "right" {
		btn = "3"
	} else if button == "middle" {
		btn = "2"
	}
	switch action {
	case "move":
		return runLinuxCmd(2*time.Second, "xdotool", "mousemove", x, y) == nil
	case "down":
		return runLinuxCmd(2*time.Second, "xdotool", "mousemove", x, y, "mousedown", btn) == nil
	case "up":
		return runLinuxCmd(2*time.Second, "xdotool", "mousemove", x, y, "mouseup", btn) == nil
	case "click":
		return runLinuxCmd(2*time.Second, "xdotool", "mousemove", x, y, "click", btn) == nil
	case "dblclick":
		return runLinuxCmd(2*time.Second, "xdotool", "mousemove", x, y, "click", "--repeat", "2", btn) == nil
	}
	return false
}

func screenScroll(_ int, _, _, _, dy float64) {
	if isWaylandSession() || !hasX11Display() {
		if _, err := exec.LookPath("ydotool"); err == nil {
			step := "1"
			if dy < 0 {
				step = "-1"
			}
			_ = runLinuxCmd(2*time.Second, "ydotool", "mousemove", "--wheel", "-y", step)
			return
		}
	}
	if dy > 0 {
		_ = runLinuxCmd(2*time.Second, "xdotool", "click", "4")
	} else if dy < 0 {
		_ = runLinuxCmd(2*time.Second, "xdotool", "click", "5")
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

var linuxEvdevKey = map[string]int{
	"Escape": 1, "1": 2, "2": 3, "3": 4, "4": 5, "5": 6, "6": 7, "7": 8, "8": 9, "9": 10, "0": 11,
	"minus": 12, "equal": 13, "BackSpace": 14, "Tab": 15,
	"q": 16, "w": 17, "e": 18, "r": 19, "t": 20, "y": 21, "u": 22, "i": 23, "o": 24, "p": 25,
	"bracketleft": 26, "bracketright": 27, "Return": 28, "Enter": 28,
	"LeftControl": 29, "Control_L": 29, "ctrl": 29, "control": 29,
	"a": 30, "s": 31, "d": 32, "f": 33, "g": 34, "h": 35, "j": 36, "k": 37, "l": 38,
	"semicolon": 39, "apostrophe": 40, "grave": 41,
	"LeftShift": 42, "Shift_L": 42, "shift": 42, "backslash": 43,
	"z": 44, "x": 45, "c": 46, "v": 47, "b": 48, "n": 49, "m": 50,
	"comma": 51, "period": 52, "slash": 53,
	"RightShift": 54, "Shift_R": 54,
	"LeftAlt": 56, "Alt_L": 56, "alt": 56, "option": 56,
	"space": 57, "Caps_Lock": 58,
	"F1": 59, "F2": 60, "F3": 61, "F4": 62, "F5": 63, "F6": 64, "F7": 65, "F8": 66, "F9": 67, "F10": 68,
	"F11": 87, "F12": 88,
	"RightControl": 97, "Control_R": 97, "RightAlt": 100, "Alt_R": 100,
	"Home": 102, "Up": 103, "Prior": 104, "Page_Up": 104, "Left": 105, "Right": 106,
	"End": 107, "Down": 108, "Next": 109, "Page_Down": 109, "Insert": 110, "Delete": 111,
	"LeftSuper": 125, "Super_L": 125, "Win": 125, "super": 125, "win": 125, "meta": 125, "cmd": 125,
	"RightSuper": 126, "Super_R": 126, "Print": 99,
}

func ydotoolKey(action, key string, mods []string) bool {
	if _, err := exec.LookPath("ydotool"); err != nil {
		return false
	}
	code, ok := linuxEvdevKey[key]
	if !ok {
		code, ok = linuxEvdevKey[strings.ToLower(key)]
	}
	if !ok {
		return false
	}
	var args []string
	args = append(args, "key")
	switch action {
	case "key_down":
		args = append(args, strconv.Itoa(code)+":1")
	case "key_up":
		args = append(args, strconv.Itoa(code)+":0")
	default:
		var modCodes []int
		for _, m := range mods {
			if mc, ok := linuxEvdevKey[strings.ToLower(m)]; ok {
				modCodes = append(modCodes, mc)
			}
		}
		for _, mc := range modCodes {
			args = append(args, strconv.Itoa(mc)+":1")
		}
		args = append(args, strconv.Itoa(code)+":1", strconv.Itoa(code)+":0")
		for i := len(modCodes) - 1; i >= 0; i-- {
			args = append(args, strconv.Itoa(modCodes[i])+":0")
		}
	}
	return runLinuxCmd(2*time.Second, "ydotool", args...) == nil
}

func screenKey(action, key, text string, mods []string) {
	if isWaylandSession() || !hasX11Display() {
		if action == "char" && text != "" {
			if _, err := exec.LookPath("wtype"); err == nil {
				if runLinuxCmd(2*time.Second, "wtype", text) == nil {
					return
				}
			}
			if _, err := exec.LookPath("ydotool"); err == nil {
				if runLinuxCmd(2*time.Second, "ydotool", "type", "--", text) == nil {
					return
				}
			}
		} else if ydotoolKey(action, key, mods) {
			return
		}
	}

	if action == "char" && text != "" {
		if runLinuxCmd(2*time.Second, "xdotool", "type", "--clearmodifiers", "--", text) == nil {
			return
		}
		if _, err := exec.LookPath("ydotool"); err == nil {
			_ = runLinuxCmd(2*time.Second, "ydotool", "type", "--", text)
		}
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
		if runLinuxCmd(2*time.Second, "xdotool", "key", strings.Join(parts, "+")) == nil {
			return
		}
		_ = ydotoolKey(action, key, mods)
		return
	}
	switch action {
	case "key_down":
		if runLinuxCmd(2*time.Second, "xdotool", "keydown", k) != nil {
			_ = ydotoolKey(action, key, mods)
		}
	case "key_up":
		if runLinuxCmd(2*time.Second, "xdotool", "keyup", k) != nil {
			_ = ydotoolKey(action, key, mods)
		}
	case "key":
		if runLinuxCmd(2*time.Second, "xdotool", "key", k) != nil {
			_ = ydotoolKey(action, key, mods)
		}
	}
}

func GetClipboardText() string { text, _ := ReadClipboardText(); return text }

func ReadClipboardText() (string, error) {
	if isWaylandSession() {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			out, err := runLinuxCmdOutput(2*time.Second, "wl-paste", "--no-newline")
			if err == nil {
				return string(out), nil
			}
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		out, err := runLinuxCmdOutput(2*time.Second, "xclip", "-o", "-selection", "clipboard")
		if err == nil {
			return string(out), nil
		}
	}
	if _, err := exec.LookPath("xsel"); err == nil {
		out, err := runLinuxCmdOutput(2*time.Second, "xsel", "-ob")
		return string(out), err
	}
	out, err := runLinuxCmdOutput(2*time.Second, "xclip", "-o", "-selection", "clipboard")
	return string(out), err
}

func SetClipboardText(text string) error {
	if isWaylandSession() {
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd := ipc.LinuxUserCommand(nil, "wl-copy")
			cmd.Stdin = strings.NewReader(text)
			if err := cmd.Run(); err == nil {
				return nil
			}
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		cmd := ipc.LinuxUserCommand(nil, "xclip", "-i", "-selection", "clipboard")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	cmd := ipc.LinuxUserCommand(nil, "xsel", "-ib")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
