//go:build darwin

package main

import (
	"bytes"
	"image/jpeg"
	"image/png"
	"net"
	"os"
	"os/user"
	"strings"
	"time"

	"noduno/internal/protocol"
)

// runSessionHelper runs inside the logged-in macOS Aqua GUI session (LaunchAgent)
// and serves TCC-protected desktop, input, clipboard, and popup requests to the
// root LaunchDaemon over an authenticated Unix domain socket.
func runSessionHelper(sockPath string) {
	if sockPath == "" {
		sockPath = darwinIPCSocketPath
	}
	token := strings.TrimSpace(os.Getenv("NODUNO_IPC_TOKEN"))
	if token == "" {
		if raw, err := os.ReadFile(darwinIPCTokenPath); err == nil {
			token = strings.TrimSpace(string(raw))
		}
	}
	if token == "" {
		return
	}

	var conn net.Conn
	var err error
	for i := 0; i < 10; i++ {
		conn, err = net.DialTimeout("unix", sockPath, 2*time.Second)
		if err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		return
	}
	defer conn.Close()

	uname := ""
	if u, err := user.Current(); err == nil {
		uname = u.Username
	}
	if err := writeIPC(conn, ipcRequest{
		ID:        "auth",
		Op:        "auth",
		Token:     token,
		SessionID: uint32(os.Getuid()),
		Username:  uname,
	}); err != nil {
		return
	}
	var authResp ipcResponse
	if err := readIPC(conn, &authResp); err != nil || !authResp.OK {
		return
	}

	var buf bytes.Buffer
	for {
		var req ipcRequest
		if err := readIPC(conn, &req); err != nil {
			return
		}
		resp := ipcResponse{ID: req.ID}
		switch req.Op {
		case "ping":
			resp.OK = true
		case "displays":
			resp.Displays = listDisplays()
			resp.OK = true
		case "capture":
			sc := req.Scale
			if sc <= 0 {
				sc = 1.0
			}
			img, err := captureDisplay(req.Display, sc)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Width, resp.Height = img.Bounds().Dx(), img.Bounds().Dy()
				buf.Reset()
				if req.Format == "png" {
					enc := png.Encoder{CompressionLevel: png.BestSpeed}
					err = enc.Encode(&buf, img)
				} else {
					q := req.Quality
					if q < 10 || q > 95 {
						q = 75
					}
					err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: q})
				}
				if err != nil {
					resp.Error = err.Error()
				} else {
					resp.JPEG = append([]byte(nil), buf.Bytes()...)
					resp.OK = true
				}
			}
		case "input":
			if req.ScreenFrame != nil {
				f := *req.ScreenFrame
				switch f.Kind {
				case "mouse":
					screenMouse(f.Display, f.Action, f.X, f.Y, f.Button)
				case "scroll":
					screenScroll(f.Display, f.X, f.Y, f.DeltaX, f.DeltaY)
				case "key":
					screenKey(f.Action, f.Key, f.Text, f.Modifiers)
				}
			}
			resp.OK = true
		case "clip.get":
			resp.ClipText = getClipboardText()
			resp.OK = true
		case "clip.set":
			if err := setClipboardText(req.ClipText); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "clip.clear":
			_ = setClipboardText("")
			resp.OK = true
		case "popup":
			if req.Popup != nil {
				res, err := showNativePopup(*req.Popup)
				if err != nil {
					resp.Error = err.Error()
				} else {
					resp.PopupRes = &res
					resp.OK = true
				}
			} else {
				resp.Error = "missing popup request"
			}
		default:
			resp.Error = "unsupported macOS helper op: " + req.Op
		}
		if err := writeIPC(conn, resp); err != nil {
			return
		}
		_ = protocol.Display{}
	}
}
