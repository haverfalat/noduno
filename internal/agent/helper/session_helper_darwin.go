//go:build darwin

package helper

import (
	"bytes"
	"image/jpeg"
	"net"
	"os"
	"os/user"
	"strings"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/popup"
	"noduno/internal/agent/screen"
	"noduno/pkg/media/codec"
)

func Run(sockPath string) {
	if sockPath == "" {
		sockPath = ipc.DarwinIPCSocketPath
	}
	token := strings.TrimSpace(os.Getenv("NODUNO_IPC_TOKEN"))
	if token == "" {
		if raw, err := os.ReadFile(ipc.DarwinIPCTokenPath); err == nil {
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
	if err := ipc.Write(conn, ipc.Request{
		ID:        "auth",
		Op:        "auth",
		Token:     token,
		SessionID: uint32(os.Getuid()),
		Username:  uname,
	}); err != nil {
		return
	}
	var authResp ipc.Response
	if err := ipc.Read(conn, &authResp); err != nil || !authResp.OK {
		return
	}

	var buf bytes.Buffer
	var pngEncoder codec.PNGStreamEncoder
	for {
		var req ipc.Request
		if err := ipc.Read(conn, &req); err != nil {
			return
		}
		resp := ipc.Response{ID: req.ID}
		switch req.Op {
		case "ping":
			resp.OK = true
		case "displays":
			resp.Displays = screen.ListDisplays()
			resp.OK = true
		case "capture":
			sc := req.Scale
			if sc <= 0 {
				sc = 1.0
			}
			img, err := screen.CaptureDisplay(req.Display, sc)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Width, resp.Height = img.Bounds().Dx(), img.Bounds().Dy()
				buf.Reset()
				if req.Format == "png" {
					err = pngEncoder.Encode(&buf, img)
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
					screen.Mouse(f.Display, f.Action, f.X, f.Y, f.Button)
				case "scroll":
					screen.Scroll(f.Display, f.X, f.Y, f.DeltaX, f.DeltaY)
				case "key":
					screen.Key(f.Action, f.Key, f.Text, f.Modifiers)
				}
			}
			resp.OK = true
		case "clip.get":
			text, err := screen.ReadClipboardText()
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.ClipText = text
				resp.OK = true
			}
		case "clip.set":
			if err := screen.SetClipboardText(req.ClipText); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "clip.clear":
			_ = screen.SetClipboardText("")
			resp.OK = true
		case "popup":
			if req.Popup != nil {
				res, err := popup.Show(*req.Popup)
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
		if err := ipc.Write(conn, resp); err != nil {
			return
		}
	}
}
