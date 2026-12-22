//go:build windows

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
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

	pty "github.com/aymanbagabas/go-pty"
	"noduno/internal/protocol"
	"noduno/internal/transport"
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

// runSessionHelper runs inside an interactive Windows user session (Session 1+, winsta0\default)
// and serves desktop/input/clipboard/popup/user-exec requests over authenticated loopback IPC.
func runSessionHelper(addr string) {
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
	if err := writeIPC(conn, ipcRequest{
		ID:        "auth",
		Op:        "auth",
		Token:     token,
		SessionID: currentSessionID(),
		Username:  uname,
	}); err != nil {
		return
	}
	var authResp ipcResponse
	if err := readIPC(conn, &authResp); err != nil || !authResp.OK {
		return
	}

	var camera *cameraWindow
	defer func() { camera.close() }()

	type helperTerm struct {
		pty    pty.Pty
		cancel context.CancelFunc
		once   sync.Once
	}
	var termMu sync.Mutex
	terms := map[string]*helperTerm{}
	var ipcWriteMu sync.Mutex
	sendAsync := func(r ipcResponse) {
		ipcWriteMu.Lock()
		_ = writeIPC(conn, r)
		ipcWriteMu.Unlock()
	}
	defer func() {
		termMu.Lock()
		for _, ht := range terms {
			ht.once.Do(func() {
				ht.cancel()
				_ = ht.pty.Close()
			})
		}
		terms = nil
		termMu.Unlock()
	}()
	var previous *image.RGBA
	var previousHash uint64
	var buf bytes.Buffer
	savePrevious := func(src *image.RGBA, h uint64) {
		if src == nil {
			previous, previousHash = nil, 0
			return
		}
		if previous == nil || previous.Bounds() != src.Bounds() || len(previous.Pix) != len(src.Pix) {
			previous = image.NewRGBA(src.Bounds())
		}
		copy(previous.Pix, src.Pix)
		previousHash = h
	}

	handleReq := func(req ipcRequest) (resp ipcResponse, reply bool) {
		resp = ipcResponse{ID: req.ID}
		reply = true
		defer func() {
			if r := recover(); r != nil {
				resp = ipcResponse{ID: req.ID, Error: fmt.Sprintf("helper panic recovered: %v", r)}
				reply = true
			}
		}()
		switch req.Op {
		case "ping":
			resp.OK = true
		case "sas":
			if err := sendWindowsSAS(); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "displays":
			detach := attachToInputDesktop()
			resp.Displays = listDisplaysDirect()
			detach()
			resp.OK = true
		case "capture":
			detach := attachToInputDesktop()
			defer detach()
			sc := req.Scale
			if sc <= 0 {
				sc = 1.0
			}
			img, err := captureDisplayDirect(req.Display, sc)
			if err != nil {
				resp.Error = err.Error()
			} else {
				h := hashImage(img)
				if req.LastHash != 0 && h == req.LastHash {
					resp.Hash = h
					resp.Unchanged = true
					resp.OK = true
					break
				}
				resp.Width, resp.Height = img.Bounds().Dx(), img.Bounds().Dy()
				buf.Reset()
				rgba, _ := img.(*image.RGBA)
				encImg := img
				if req.AllowPatch && req.LastHash != 0 && req.LastHash == previousHash && rgba != nil && previous != nil {
					encImg, resp.Patch, resp.X, resp.Y = desktopRegion(previous, rgba, true, req.Tiles, &buf)
					if encImg == nil {
						savePrevious(rgba, h)
						resp.Hash = h
						resp.Unchanged = true
						resp.OK = true
						break
					}
				}
				savePrevious(rgba, h)
				begin := time.Now()
				if req.Format == "png" {
					enc := png.Encoder{CompressionLevel: png.BestSpeed}
					err = enc.Encode(&buf, encImg)
				} else {
					q := req.Quality
					if q <= 0 || q > 100 {
						q = 72
					}
					err = encodeFastJPEG(&buf, encImg, q)
				}
				if err != nil {
					resp.Error = err.Error()
				} else {
					resp.JPEG = buf.Bytes()
					resp.EncodeUS = uint32(time.Since(begin).Microseconds())
					resp.Hash = h
					resp.OK = true
				}
			}
		case "input":
			detach := attachToInputDesktop()
			defer detach()
			if req.ScreenFrame != nil {
				f := *req.ScreenFrame
				switch f.Kind {
				case "mouse":
					screenMouseDirect(f.Display, f.Action, f.X, f.Y, f.Button)
				case "scroll":
					screenScrollDirect(f.Display, f.X, f.Y, f.DeltaX, f.DeltaY)
				case "key":
					if isCtrlAltDel(f.Key, f.Modifiers) {
						_ = sendWindowsSAS()
					} else {
						screenKeyDirect(f.Action, f.Key, f.Text, f.Modifiers)
					}
				}
			}
			resp.OK = true
		case "clip.get":
			resp.ClipText = getClipboardTextDirect()
			resp.OK = true
		case "clip.set":
			if err := setClipboardTextDirect(req.ClipText); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "clip.clear":
			if err := setClipboardTextDirect(""); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "cam.stop":
			camera.close()
			camera = nil
			resp.OK = true
		case "cam.frame":
			wantW, wantH := req.ReqW, req.ReqH
			if wantW <= 0 || wantH <= 0 {
				wantW, wantH = 1280, 720
			}
			if camera == nil || camera.index != req.Display || camera.reqW != wantW || camera.reqH != wantH {
				camera.close()
				camera = openCameraWindow(req.Display, wantW, wantH, req.Quality)
			}
			if frame, ok := camera.frame(req.Quality, req.LastHash); ok {
				resp = frame
				resp.ID = req.ID
			} else {
				errText := frame.Error
				if errText == "" {
					errText = "camera unavailable or in use"
				}
				camera.close()
				camera = nil
				resp.Error = errText
			}
		case "popup":
			if req.Popup != nil {
				res, err := showNativePopupDirect(*req.Popup)
				if err != nil {
					resp.Error = err.Error()
				} else {
					resp.PopupRes = &res
					resp.OK = true
				}
			}
		case "term.open":
			if err := terminalSupport(); err != nil {
				resp.Error = err.Error()
				break
			}
			tPty, err := pty.New()
			if err != nil {
				resp.Error = err.Error()
				break
			}
			shell, err := powerShellPath()
			if err != nil {
				_ = tPty.Close()
				resp.Error = err.Error()
				break
			}
			tCtx, tCancel := context.WithCancel(context.Background())
			tCmd := tPty.CommandContext(tCtx, shell, "-NoLogo", "-NoProfile")
			tCmd.Env = append(os.Environ(), "TERM=xterm-256color")
			if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
				tCmd.Dir = home
			}
			cols, rows := req.ReqW, req.ReqH
			if cols <= 0 {
				cols = 120
			}
			if rows <= 0 {
				rows = 30
			}
			_ = tPty.Resize(max(20, min(cols, 500)), max(5, min(rows, 200)))
			if err := tCmd.Start(); err != nil {
				tCancel()
				_ = tPty.Close()
				resp.Error = err.Error()
				break
			}
			ht := &helperTerm{pty: tPty, cancel: tCancel}
			termMu.Lock()
			terms[req.ID] = ht
			termMu.Unlock()

			resp.OK = true
			resp.Output = uname
			resp.ExitCode = int(currentSessionID())

			go func(id string, h *helperTerm) {
				defer func() {
					h.once.Do(func() {
						h.cancel()
						_ = h.pty.Close()
					})
					termMu.Lock()
					delete(terms, id)
					termMu.Unlock()
				}()
				go func() {
					_ = tCmd.Wait()
					h.once.Do(func() {
						_ = h.pty.Close()
					})
				}()
				buf := make([]byte, 32<<10)
				for {
					n, rErr := h.pty.Read(buf)
					if n > 0 {
						chunk := make([]byte, n)
						copy(chunk, buf[:n])
						sendAsync(ipcResponse{ID: id, Kind: "term.output", JPEG: chunk})
					}
					if rErr != nil {
						sendAsync(ipcResponse{ID: id, Kind: "term.exit"})
						return
					}
				}
			}(req.ID, ht)
		case "term.input":
			termMu.Lock()
			ht := terms[req.ID]
			termMu.Unlock()
			if ht != nil && len(req.TermData) > 0 {
				_, _ = ht.pty.Write(req.TermData)
			}
			return ipcResponse{}, false
		case "term.resize":
			termMu.Lock()
			ht := terms[req.ID]
			termMu.Unlock()
			if ht != nil {
				_ = ht.pty.Resize(max(20, min(req.ReqW, 500)), max(5, min(req.ReqH, 200)))
			}
			return ipcResponse{}, false
		case "term.close":
			termMu.Lock()
			ht := terms[req.ID]
			delete(terms, req.ID)
			termMu.Unlock()
			if ht != nil {
				ht.once.Do(func() {
					ht.cancel()
					_ = ht.pty.Close()
				})
			}
			return ipcResponse{}, false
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
			if err := applyHelperLockState(st); err != nil {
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
			if err := applyHelperDemoStart(cfg); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
		case "demo.frame":
			if err := applyHelperDemoFrame(req.DemoFrame); err != nil {
				resp.Error = err.Error()
			} else {
				resp.OK = true
			}
			if req.ID == "" {
				return ipcResponse{}, false
			}
		case "demo.stop":
			applyHelperDemoStop()
			resp.OK = true
		case "media.start":
			// Launch the WPF media player inside the interactive Session 1+ desktop
			// so video windows are actually visible to the logged-in user.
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
			app, title := readLocalForegroundWindow()
			resp.Output = app + "\x00" + title
			resp.OK = true
		case "window.list":
			resp.Output = readLocalOpenWindows()
			resp.OK = true
		default:
			resp.Error = "unknown helper op: " + req.Op
		}
		return resp, reply
	}

	for {
		var req ipcRequest
		if err := readIPC(conn, &req); err != nil {
			return
		}
		resp, reply := handleReq(req)
		if !reply {
			continue
		}
		if req.BinaryMedia && len(resp.JPEG) > 0 {
			ipcWriteMu.Lock()
			err := writeIPCMedia(conn, resp)
			ipcWriteMu.Unlock()
			if err != nil {
				return
			}
			continue
		}
		ipcWriteMu.Lock()
		err := writeIPC(conn, resp)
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
