//go:build windows

package helper

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"noduno/internal/agent/camera"
	"noduno/internal/agent/collector"
	"noduno/internal/agent/ipc"
	"noduno/internal/agent/lock"
	"noduno/internal/agent/popup"
	"noduno/internal/agent/screen"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

func isCtrlAltDel(key string, mods []string) bool {
	if key != "Delete" && key != "delete" && key != "Del" && key != "del" {
		return false
	}
	var hasCtrl, hasAlt bool
	for _, m := range mods {
		switch m {
		case "ctrl", "control", "Ctrl", "Control":
			hasCtrl = true
		case "alt", "Alt":
			hasAlt = true
		}
	}
	return hasCtrl && hasAlt
}

func Run(addr string) {
	token := os.Getenv("NODUNO_IPC_TOKEN")
	if addr == "" || token == "" {
		return
	}
	conn, err := dialLoopbackWithRetry(addr, 5*time.Second)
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
		SessionID: ipc.CurrentSessionID(),
		Username:  uname,
	}); err != nil {
		return
	}
	var authResp ipc.Response
	if err := ipc.Read(conn, &authResp); err != nil || !authResp.OK {
		return
	}

	var camWin *camera.CameraWindow
	defer func() { camWin.Close() }()

	terminals := &helperTerminals{terms: make(map[string]*helperTerm)}
	var ipcWriteMu sync.Mutex
	sendAsync := func(r ipc.Response) {
		ipcWriteMu.Lock()
		_ = ipc.Write(conn, r)
		ipcWriteMu.Unlock()
	}
	defer terminals.close()
	var capture helperCapture

	handleReq := func(req ipc.Request) (resp ipc.Response, reply bool) {
		resp = ipc.Response{ID: req.ID}
		reply = true
		defer func() {
			if r := recover(); r != nil {
				resp = ipc.Response{ID: req.ID, Error: fmt.Sprintf("helper panic recovered: %v", r)}
				reply = true
			}
		}()
		switch req.Op {
		case "ping":
			resp.OK = true
		case "sas":
			if err := ipc.SendWindowsSAS(); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "displays":
			detach := ipc.AttachToInputDesktop()
			resp.Displays = screen.ListDisplaysDirect()
			detach()
			resp.OK = true
		case "capture":
			capture.grab(req, &resp)
		case "input":
			detach := ipc.AttachToInputDesktop()
			defer detach()
			if req.ScreenFrame != nil {
				f := *req.ScreenFrame
				switch f.Kind {
				case "mouse":
					screen.ScreenMouseDirect(f.Display, f.Action, f.X, f.Y, f.Button)
				case "scroll":
					screen.ScreenScrollDirect(f.Display, f.X, f.Y, f.DeltaX, f.DeltaY)
				case "key":
					if isCtrlAltDel(f.Key, f.Modifiers) {
						_ = ipc.SendWindowsSAS()
					} else {
						screen.ScreenKeyDirect(f.Action, f.Key, f.Text, f.Modifiers)
					}
				}
			}
			resp.OK = true
		case "clip.get":
			text, err := screen.ReadClipboardTextDirect()
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.ClipText = text
				resp.OK = true
			}
		case "clip.set":
			if err := screen.SetClipboardTextDirect(req.ClipText); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "clip.clear":
			if err := screen.SetClipboardTextDirect(""); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "cam.stop":
			camWin.Close()
			camWin = nil
			resp.OK = true
		case "cam.frame":
			wantW, wantH := req.ReqW, req.ReqH
			if wantW <= 0 || wantH <= 0 {
				wantW, wantH = 1280, 720
			}
			if camWin == nil || camWin.Index != req.Display || camWin.ReqW != wantW || camWin.ReqH != wantH {
				camWin.Close()
				camWin = camera.OpenCameraWindow(req.Display, wantW, wantH, req.Quality)
			}
			if frame, ok := camWin.Frame(req.Quality, req.LastHash); ok {
				resp = frame
				resp.ID = req.ID
			} else {
				errText := frame.Error
				if errText == "" {
					errText = "camera unavailable or in use"
				}
				camWin.Close()
				camWin = nil
				resp.Error = errText
			}
		case "popup":
			if req.Popup != nil {
				res, err := popup.ShowDirect(*req.Popup)
				if err != nil {
					resp.Error = err.Error()
				} else {
					resp.PopupRes = &res
					resp.OK = true
				}
			}
		case "term.open":
			terminals.open(req, &resp, uname, sendAsync)
		case "term.input", "term.resize", "term.close":
			terminals.update(req)
			return ipc.Response{}, false
		case "exec":
			cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", req.Command)
			if req.Dir != "" {
				cmd.Dir = req.Dir
			}
			if cmd.Dir == "" {
				if h, err := os.UserHomeDir(); err == nil {
					cmd.Dir = filepath.Clean(h)
				}
			}
			out, err := cmd.CombinedOutput()
			resp.Output = string(out)
			if err != nil {
				resp.Error = err.Error()
				resp.ExitCode = 1
			} else {
				resp.OK = true
			}
		case "lock.apply":
			st := protocol.DeviceLockState{}
			if req.Lock != nil {
				st = *req.Lock
			}
			if err := lock.ApplyHelperState(st); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
				resp.Lock = &st
			}
		case "demo.start":
			cfg := protocol.DemoConfig{Mode: "window"}
			if req.Demo != nil {
				cfg = *req.Demo
			}
			if err := lock.ApplyHelperDemoStart(cfg); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "demo.frame":
			if err := lock.ApplyHelperDemoFrame(req.DemoFrame); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
			if req.ID == "" {
				return ipc.Response{}, false
			}
		case "demo.stop":
			lock.ApplyHelperDemoStop()
			resp.OK = true
		case "media.start":

			if strings.TrimSpace(req.Command) == "" {
				resp.Error = "media script path is required"
			} else {
				cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-File", req.Command)
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				if err := cmd.Start(); err != nil {
					resp.Error = err.Error()
				} else {
					go func() { _ = cmd.Wait() }()
					resp.OK = true
					resp.Output = strconv.Itoa(cmd.Process.Pid)
				}
			}
		case "window.active":
			app, title := collector.ReadLocalForegroundWindow()
			resp.Output = app + "\x00" + title
			resp.OK = true
		case "window.list":
			resp.Output = collector.ReadLocalOpenWindows()
			resp.OK = true
		default:
			resp.Error = "unknown helper op: " + req.Op
		}
		return resp, reply
	}

	for {
		var req ipc.Request
		if err := ipc.Read(conn, &req); err != nil {
			return
		}
		resp, reply := handleReq(req)
		if !reply {
			continue
		}
		if req.BinaryMedia && len(resp.JPEG) > 0 {
			ipcWriteMu.Lock()
			err := ipc.WriteMedia(conn, resp)
			ipcWriteMu.Unlock()
			if err != nil {
				return
			}
			continue
		}
		ipcWriteMu.Lock()
		err := ipc.Write(conn, resp)
		ipcWriteMu.Unlock()
		if err != nil {
			return
		}
	}
}

func dialLoopbackWithRetry(addr string, maxWait time.Duration) (net.Conn, error) {
	deadline := time.Now().Add(maxWait)
	for {
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			transport.ConfigureDirectTCP(c)
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(250 * time.Millisecond)
	}
}
