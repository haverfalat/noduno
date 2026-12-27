package rdp

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gordp "github.com/gen2brain/rdp"
	"noduno/pkg/client"
)

type rdpMsg struct {
	Kind      string   `json:"kind"`
	Username  string   `json:"username,omitempty"`
	Password  string   `json:"password,omitempty"`
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
	Quality   int      `json:"quality,omitempty"`
	Action    string   `json:"action,omitempty"`
	Button    string   `json:"button,omitempty"`
	X         float64  `json:"x,omitempty"`
	Y         float64  `json:"y,omitempty"`
	DX        float64  `json:"dx,omitempty"`
	DY        float64  `json:"dy,omitempty"`
	Key       string   `json:"key,omitempty"`
	Text      string   `json:"text,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	Clipboard string   `json:"clipboard,omitempty"`
}

type rdpReply struct {
	Kind      string `json:"kind"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Clipboard string `json:"clipboard,omitempty"`
	Error     string `json:"error,omitempty"`
}

func Serve(stream *client.Stream) {
	var writeMu sync.Mutex
	sendJSON := func(r rdpReply) {
		writeMu.Lock()
		defer writeMu.Unlock()
		stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_ = stream.WriteJSON(r)
	}

	var initMsg rdpMsg
	for {
		stream.SetReadDeadline(time.Now().Add(60 * time.Second))
		if err := stream.ReadJSON(&initMsg); err != nil {
			return
		}
		if initMsg.Kind == "connect" {
			break
		}
	}

	domain, user := splitDomainUser(strings.TrimSpace(initMsg.Username))
	if user == "" {
		sendJSON(rdpReply{Kind: "error", Error: "Username is required for RDP login"})
		return
	}

	w := clampInt(initMsg.Width, 640, 2560, 1440)
	h := clampInt(initMsg.Height, 480, 1440, 900)
	quality := int32(clampInt(initMsg.Quality, 35, 95, 78))

	cli := gordp.NewClient(
		"127.0.0.1:3389",
		domain,
		user,
		initMsg.Password,
		gordp.WithDesktopSize(uint16(w), uint16(h)),
		gordp.WithClientName("noduno"),
		gordp.WithTimeout(15*time.Second),
	)
	cli.OnClipboard = func(text string) {
		if text != "" {
			sendJSON(rdpReply{Kind: "clipboard", Clipboard: text})
		}
	}

	if err := cli.Connect(); err != nil {
		sendJSON(rdpReply{Kind: "error", Error: friendlyRDPError(err)})
		return
	}
	defer cli.Close()

	actualW, actualH := cli.DesktopSize()
	if actualW <= 0 || actualH <= 0 {
		actualW, actualH = w, h
	}
	sendJSON(rdpReply{Kind: "ready", Width: actualW, Height: actualH})

	done := make(chan struct{})
	var closeOnce sync.Once
	stop := func() {
		closeOnce.Do(func() {
			close(done)
			_ = cli.Close()
		})
	}
	defer stop()

	var qualityAtom atomic.Int32
	qualityAtom.Store(quality)

	go func() {
		defer stop()
		var seq uint64
		var buf bytes.Buffer
		firstSent := false
		for {
			select {
			case <-done:
				return
			default:
			}
			n, err := cli.PumpFrame(33 * time.Millisecond)
			if err != nil {
				select {
				case <-done:
				default:
					sendJSON(rdpReply{Kind: "error", Error: friendlyRDPError(err)})
				}
				return
			}
			if n == 0 && firstSent {
				continue
			}
			fb := cli.Framebuffer()
			if fb == nil {
				continue
			}
			b := fb.Bounds()
			fw, fh := b.Dx(), b.Dy()
			if fw <= 0 || fh <= 0 {
				continue
			}
			buf.Reset()
			q := int(qualityAtom.Load())
			if err := jpeg.Encode(&buf, fb, &jpeg.Options{Quality: q}); err != nil {
				continue
			}
			seq++
			firstSent = true
			writeMu.Lock()
			stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
			wErr := stream.WriteMediaFrame(client.MediaFrame{
				Format: "jpeg",
				Width:  fw,
				Height: fh,
				Seq:    seq,
				Data:   buf.Bytes(),
			})
			writeMu.Unlock()
			if wErr != nil {
				return
			}
		}
	}()

	for {
		stream.SetReadDeadline(time.Now().Add(5 * time.Minute))
		var msg rdpMsg
		if err := stream.ReadJSON(&msg); err != nil {
			return
		}
		select {
		case <-done:
			return
		default:
		}
		dw, dh := cli.DesktopSize()
		if dw <= 0 || dh <= 0 {
			dw, dh = actualW, actualH
		}
		switch msg.Kind {
		case "config":
			if msg.Quality > 0 {
				qualityAtom.Store(int32(clampInt(msg.Quality, 35, 95, 78)))
			}
		case "mouse":
			px := normToCoord(msg.X, dw)
			py := normToCoord(msg.Y, dh)
			switch msg.Action {
			case "move":
				_ = cli.MouseMove(px, py)
			case "down":
				_ = cli.MouseButton(mapButton(msg.Button), true, px, py)
			case "up":
				_ = cli.MouseButton(mapButton(msg.Button), false, px, py)
			}
		case "scroll":
			px := normToCoord(msg.X, dw)
			py := normToCoord(msg.Y, dh)
			if msg.DY != 0 {
				amount := int16(msg.DY * 120)
				if amount == 0 {
					if msg.DY > 0 {
						amount = 120
					} else {
						amount = -120
					}
				}
				_ = cli.MouseWheel(px, py, amount)
			}
		case "key":
			handleKey(cli, msg)
		case "clipboard":
			if msg.Clipboard != "" {
				_ = cli.SetClipboard(msg.Clipboard)
			}
		}
	}
}

func splitDomainUser(raw string) (string, string) {
	if idx := strings.IndexByte(raw, '\\'); idx > 0 {
		return raw[:idx], raw[idx+1:]
	}
	return "", raw
}

func clampInt(v, lo, hi, fallback int) int {
	if v <= 0 {
		return fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func normToCoord(n float64, size int) uint16 {
	if n < 0 {
		n = 0
	} else if n > 1 {
		n = 1
	}
	v := int(n * float64(size-1))
	if v < 0 {
		v = 0
	}
	return uint16(v)
}

func mapButton(b string) gordp.MouseButton {
	switch strings.ToLower(b) {
	case "right":
		return gordp.ButtonRight
	case "middle":
		return gordp.ButtonMiddle
	default:
		return gordp.ButtonLeft
	}
}

func friendlyRDPError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "connection refused") || strings.Contains(low, "actively refused"):
		return "RDP port 3389 is closed on this machine. Make sure Remote Desktop is enabled in Windows Settings."
	case strings.Contains(low, "logon") || strings.Contains(low, "password") || strings.Contains(low, "ntlm") || strings.Contains(low, "credssp") || strings.Contains(low, "status_logon_failure") || strings.Contains(low, "access_denied"):
		return "RDP login failed. Check the username and password (and that the account is allowed to sign in via Remote Desktop)."
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline exceeded"):
		return "Timed out connecting to RDP on this machine."
	case strings.Contains(low, "eof") || strings.Contains(low, "closed"):
		return "RDP session closed by the remote machine."
	default:
		return fmt.Sprintf("RDP error: %s", msg)
	}
}

func handleKey(cli *gordp.Client, msg rdpMsg) {
	if msg.Action == "char" && msg.Text != "" {
		_ = cli.TypeUnicode(msg.Text)
		return
	}
	code, ext, ok := lookupScancode(msg.Key)
	if !ok {
		if len([]rune(msg.Key)) == 1 && len(msg.Modifiers) == 0 {
			_ = cli.TypeUnicode(msg.Key)
		}
		return
	}

	var mods []struct {
		code byte
		ext  bool
	}
	for _, m := range msg.Modifiers {
		if mc, mext, mok := lookupScancode(m); mok {
			mods = append(mods, struct {
				code byte
				ext  bool
			}{mc, mext})
		}
	}

	for _, m := range mods {
		_ = cli.KeyScancode(m.code, true, m.ext)
	}
	_ = cli.KeyScancode(code, true, ext)
	_ = cli.KeyScancode(code, false, ext)
	for i := len(mods) - 1; i >= 0; i-- {
		_ = cli.KeyScancode(mods[i].code, false, mods[i].ext)
	}
}

func lookupScancode(name string) (byte, bool, bool) {
	k := strings.ToLower(strings.TrimSpace(name))
	switch k {
	case "escape", "esc":
		return 0x01, false, true
	case "backspace":
		return 0x0e, false, true
	case "tab":
		return 0x0f, false, true
	case "return", "enter":
		return 0x1c, false, true
	case "control", "ctrl", "control_l", "lctrl":
		return 0x1d, false, true
	case "control_r", "rctrl":
		return 0x1d, true, true
	case "shift", "shift_l", "lshift":
		return 0x2a, false, true
	case "shift_r", "rshift":
		return 0x36, false, true
	case "alt", "alt_l", "lalt":
		return 0x38, false, true
	case "alt_r", "ralt", "altgr":
		return 0x38, true, true
	case "space", " ":
		return 0x39, false, true
	case "capslock":
		return 0x3a, false, true
	case "f1":
		return 0x3b, false, true
	case "f2":
		return 0x3c, false, true
	case "f3":
		return 0x3d, false, true
	case "f4":
		return 0x3e, false, true
	case "f5":
		return 0x3f, false, true
	case "f6":
		return 0x40, false, true
	case "f7":
		return 0x41, false, true
	case "f8":
		return 0x42, false, true
	case "f9":
		return 0x43, false, true
	case "f10":
		return 0x44, false, true
	case "f11":
		return 0x57, false, true
	case "f12":
		return 0x58, false, true
	case "home":
		return 0x47, true, true
	case "up", "arrowup":
		return 0x48, true, true
	case "pageup", "prior":
		return 0x49, true, true
	case "left", "arrowleft":
		return 0x4b, true, true
	case "right", "arrowright":
		return 0x4d, true, true
	case "end":
		return 0x4f, true, true
	case "down", "arrowdown":
		return 0x50, true, true
	case "pagedown", "next":
		return 0x51, true, true
	case "insert":
		return 0x52, true, true
	case "delete", "del":
		return 0x53, true, true
	case "super", "super_l", "meta", "win", "cmd":
		return 0x5b, true, true
	case "print", "printscreen":
		return 0x37, true, true
	}
	if len(k) == 1 {
		const row1 = "1234567890-="
		if idx := strings.IndexByte(row1, k[0]); idx >= 0 {
			return byte(0x02 + idx), false, true
		}
		const row2 = "qwertyuiop[]"
		if idx := strings.IndexByte(row2, k[0]); idx >= 0 {
			return byte(0x10 + idx), false, true
		}
		const row3 = "asdfghjkl;'"
		if idx := strings.IndexByte(row3, k[0]); idx >= 0 {
			return byte(0x1e + idx), false, true
		}
		const row4 = "zxcvbnm,./"
		if idx := strings.IndexByte(row4, k[0]); idx >= 0 {
			return byte(0x2c + idx), false, true
		}
	}
	return 0, false, false
}
