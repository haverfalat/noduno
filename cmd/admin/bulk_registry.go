package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
	"noduno/internal/actions"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

// bulkRegistry binds admin execution handlers to canonical actions from internal/actions.
// Action metadata, parameter schemas, permissions, capabilities, and policies are defined once in internal/actions.
func bulkRegistry() []bulkAction {
	defs := actions.BulkEligible()
	out := make([]bulkAction, 0, len(defs))
	for _, def := range defs {
		if h, ok := bulkHandlers[def.ID]; ok {
			out = append(out, bulkAction{ActionDef: def, Handler: h})
		}
	}
	return out
}

var bulkHandlers = map[string]bulkHandler{
	"term.run": func(ctx context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "terminal")
		if err != nil {
			return "", err
		}
		defer st.Close()
		go func() {
			<-ctx.Done()
			_ = st.Close()
		}()
		if err := st.WriteJSON(protocol.TerminalFrame{
			Kind: "open", Columns: 120, Rows: 30, User: p["user"], Elevated: p["elevated"] == "true",
		}); err != nil {
			return "", err
		}
		script := strings.TrimRight(p["command"], "\r\n") + "\nexit\n"
		if err := st.WriteJSON(protocol.TerminalFrame{Kind: "input", Data: []byte(script)}); err != nil {
			return "", err
		}
		var out bytes.Buffer
		for {
			var f protocol.TerminalFrame
			if err := st.ReadJSON(&f); err != nil {
				if out.Len() > 0 {
					return strings.TrimSpace(out.String()), nil
				}
				return "", err
			}
			switch f.Kind {
			case "output":
				if out.Len() < 64<<10 {
					out.Write(f.Data)
				}
			case "error":
				return out.String(), fmt.Errorf("%s", f.Error)
			case "exit":
				txt := strings.TrimSpace(out.String())
				if f.Exit != 0 {
					return txt, fmt.Errorf("exit code %d", f.Exit)
				}
				return txt, nil
			}
		}
	},

	"notify.popup": func(ctx context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		var btns []string
		for _, s := range strings.Split(p["buttons"], ",") {
			if t := strings.TrimSpace(s); t != "" {
				btns = append(btns, t)
			}
		}
		if len(btns) == 0 {
			btns = []string{"OK"}
		}
		to, _ := strconv.Atoi(strings.TrimSpace(p["timeout"]))
		req := protocol.PopupRequest{
			Title: p["title"], Message: p["message"], Icon: p["icon"], Buttons: btns,
			LinkText: p["link_text"], LinkURL: p["link_url"], TimeoutSec: to,
			InputPrompt: p["input_prompt"] == "true",
		}
		resp, err := b.sysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "ui.popup", Popup: &req}, 3*time.Minute)
		if err != nil {
			return "", err
		}
		if resp.PopupRes == nil {
			return "Displayed (no response)", nil
		}
		msg := fmt.Sprintf("Clicked %q", resp.PopupRes.Clicked)
		if resp.PopupRes.Input != "" {
			msg += fmt.Sprintf(", Reply: %q", resp.PopupRes.Input)
		}
		return msg, nil
	},

	"sys.info": func(_ context.Context, _ *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		if d.Report == nil || d.Report.Metrics == nil {
			return fmt.Sprintf("%s %s, %d CPUs, %s", platform(d.OS), d.Arch, d.CPUs, size(d.Memory)), nil
		}
		m := d.Report.Metrics
		return fmt.Sprintf("%s, CPU %.1f%%, RAM %.1f%%, Disk %.1f%%, Up %dh", platform(d.OS), m.CPUPct, m.MemPct, m.DiskPct, m.UptimeSec/3600), nil
	},
	"sys.sleep": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "sleep"})
		return "Sleep initiated", err
	},
	"sys.reboot": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "restart"})
		return "Reboot initiated", err
	},
	"sys.shutdown": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "power.action", PowerAction: "shutdown"})
		return "Shutdown initiated", err
	},
	"device.restrict": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st := &protocol.DeviceLockState{
			InternetDisabled: p["internet_disabled"] == "true",
			ScreenLocked:     p["screen_locked"] == "true",
			InputLocked:      p["input_locked"] == "true",
			MonitorOff:       p["monitor_off"] == "true",
			LockMessage:      strings.TrimSpace(p["lock_message"]),
		}
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "lock.apply", Lock: st})
		if err != nil {
			return "", err
		}
		return formatLockSummary(resp.Lock), nil
	},
	"device.demo.stop": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "demo.stop"})
		return "Screen cast stopped", err
	},
	"web.open": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		rawURL := strings.TrimSpace(p["url"])
		if rawURL == "" {
			return "", fmt.Errorf("website URL is required")
		}
		title := strings.TrimSpace(p["title"])
		if title == "" {
			title = "Open Website"
		}
		autoOpen := p["auto_open"] != "false"
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{
			Op: "notify.popup",
			Popup: &protocol.PopupRequest{
				Title:    title,
				Message:  "Opening " + rawURL,
				Icon:     "info",
				LinkText: "Open Website",
				LinkURL:  rawURL,
				AutoOpen: autoOpen,
				Buttons:  []string{"OK"},
			},
		})
		return "Opened " + rawURL, err
	},
	"media.play": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		src := strings.TrimSpace(p["source"])
		if src == "" {
			return "", fmt.Errorf("media source is required")
		}
		vol, _ := strconv.Atoi(p["volume"])
		if vol <= 0 || vol > 100 {
			vol = 80
		}
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{
			Op: "media.play",
			MediaReq: &protocol.MediaPlayRequest{
				Source:        src,
				Kind:          p["kind"],
				Mode:          p["mode"],
				KeepOpenAtEnd: p["keep_open"] != "false",
				Loop:          p["loop"] == "true",
				Volume:        vol,
			},
		})
		return "Playing " + src, err
	},
	"media.stop": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.stop"})
		return "Media stopped", err
	},
	"media.pause": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.pause"})
		return "Media paused", err
	},
	"media.resume": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.resume"})
		return "Media resumed", err
	},
	"sys.hardware": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "hw.list"})
		if err != nil || resp.Hardware == nil {
			return "", err
		}
		batt := "none"
		if resp.Hardware.Battery != nil && resp.Hardware.Battery.Present {
			batt = fmt.Sprintf("%d%%", resp.Hardware.Battery.Percent)
		}
		return fmt.Sprintf("USB: %d | Optical: %d | Battery: %s | Sensors: %d",
			len(resp.Hardware.USB), len(resp.Hardware.Optical), batt, len(resp.Hardware.Sensors)), nil
	},
	"sys.eject": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "hw.eject"})
		return "Eject sent", err
	},

	"svc.restart": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.restart", Service: p["service"]})
		return "Restarted " + p["service"], err
	},
	"svc.start": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.start", Service: p["service"]})
		return "Started " + p["service"], err
	},
	"svc.stop": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.stop", Service: p["service"]})
		return "Stopped " + p["service"], err
	},
	"svc.startup": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.startup", Service: p["service"], Startup: p["startup"]})
		return fmt.Sprintf("Set %s startup=%s", p["service"], p["startup"]), err
	},
	"svc.list": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "svc.list"})
		if err != nil {
			return "", err
		}
		running, failed := 0, 0
		for _, s := range resp.Services {
			if s.Status == "running" {
				running++
			} else if s.Status == "failed" {
				failed++
			}
		}
		return fmt.Sprintf("%d total (%d running, %d failed)", len(resp.Services), running, failed), nil
	},

	"proc.search": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.list"})
		if err != nil {
			return "", err
		}
		q := strings.ToLower(strings.TrimSpace(p["query"]))
		var matched []string
		for _, pr := range resp.Processes {
			if strings.Contains(strings.ToLower(pr.Name), q) {
				matched = append(matched, fmt.Sprintf("%s (PID %d, %.1f%% CPU)", pr.Name, pr.PID, pr.CPU))
			}
		}
		if len(matched) == 0 {
			return "No matching processes", nil
		}
		return fmt.Sprintf("%d match(es): %s", len(matched), strings.Join(matched, ", ")), nil
	},
	"proc.kill_name": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.list"})
		if err != nil {
			return "", err
		}
		target := strings.ToLower(strings.TrimSpace(p["name"]))
		force := p["force"] == "true"
		killed := 0
		for _, pr := range resp.Processes {
			if strings.ToLower(pr.Name) == target && !pr.Critical {
				if _, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "proc.kill", PID: pr.PID, Force: force}); err == nil {
					killed++
				}
			}
		}
		return fmt.Sprintf("Terminated %d process(es)", killed), nil
	},

	"diag.ping": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		resp, err := b.sysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "ping", DiagTarget: p["target"]}, 25*time.Second)
		return resp.DiagOutput, err
	},
	"diag.dns": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "dns", DiagTarget: p["target"]})
		return resp.DiagOutput, err
	},
	"diag.security": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "sec.status"})
		if err != nil || resp.Security == nil {
			return "", err
		}
		return fmt.Sprintf("Firewall: %s | Protection: %s", resp.Security.Firewall, resp.Security.AV), nil
	},
	"diag.traceroute": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		resp, err := b.sysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "net.diag", DiagTool: "traceroute", DiagTarget: p["target"]}, 30*time.Second)
		return resp.DiagOutput, err
	},
	"diag.conns": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "net.conns"})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d active connections", len(resp.Connections)), nil
	},
	"diag.logs": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "logs.list"})
		if err != nil {
			return "", err
		}
		var lines []string
		for i, l := range resp.Logs {
			if i >= 25 {
				break
			}
			lines = append(lines, fmt.Sprintf("[%s] %s: %s", l.Level, l.Source, l.Message))
		}
		return fmt.Sprintf("%d log entries\n%s", len(resp.Logs), strings.Join(lines, "\n")), nil
	},

	"sw.apps": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		resp, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "apps.list"})
		if err != nil {
			return "", err
		}
		var names []string
		for i, a := range resp.Apps {
			if i >= 15 {
				break
			}
			names = append(names, a.Name)
		}
		return fmt.Sprintf("%d apps (sample: %s)", len(resp.Apps), strings.Join(names, ", ")), nil
	},

	"files.upload": func(ctx context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		local := p["local"]
		src, size, name, closeSource, err := openBulkSource(local)
		if err != nil {
			return "", err
		}
		defer closeSource()
		dst := remoteJoin(p["dest_dir"], name)
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		go func() { <-ctx.Done(); _ = st.Close() }()
		transfer := protocol.NewID()
		if _, err := st.UploadFile(src, protocol.FilesFrame{Op: "upload", Path: dst, Total: size, Transfer: transfer, Offset: -1}, nil); err != nil {
			return "", err
		}
		return fmt.Sprintf("Uploaded %s (%s)", dst, transferSize(size)), nil
	},

	"files.download": func(ctx context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		go func() { <-ctx.Done(); _ = st.Close() }()
		base := filepath.Base(strings.ReplaceAll(p["remote"], `\`, "/"))
		name := filepath.Base(fmt.Sprintf("%s_%s", d.Host, base))
		if browserServer() != "" {
			var verified bytes.Buffer
			stats, err := st.DownloadTo(&verified, protocol.FilesFrame{Op: "download", Path: p["remote"]}, browserDownloadLimit, nil)
			if err != nil {
				return "", err
			}
			uri, err := storage.ParseURI((&url.URL{Scheme: "webfile", Path: "/" + name}).String())
			if err != nil {
				return "", err
			}
			out, err := storage.Writer(uri)
			if err != nil {
				return "", err
			}
			if _, err := verified.WriteTo(out); err != nil {
				return "", err
			}
			if err := out.Close(); err != nil {
				return "", err
			}
			return fmt.Sprintf("Requested browser download for %s (%s)", name, transferSize(stats.Bytes)), nil
		}
		outPath := filepath.Join(p["local_dir"], fmt.Sprintf("%s_%s", d.Host, base))
		outFile, err := os.Create(outPath)
		if err != nil {
			return "", err
		}
		defer outFile.Close()
		stats, err := st.DownloadFile(outFile, protocol.FilesFrame{Op: "download", Path: p["remote"]}, nil)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Saved %s (%s)", outPath, transferSize(stats.Bytes)), nil
	},

	"files.list": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.WriteJSON(protocol.FilesFrame{Op: "list", Path: p["path"]}); err != nil {
			return "", err
		}
		var names []string
		for {
			var r protocol.FilesFrame
			if err := st.ReadJSON(&r); err != nil {
				return "", err
			}
			if r.Error != "" {
				return "", fmt.Errorf("%s", r.Error)
			}
			for _, e := range r.Entries {
				names = append(names, e.Name)
			}
			if r.Done {
				return fmt.Sprintf("%d item(s): %s", len(names), strings.Join(names[:min(20, len(names))], ", ")), nil
			}
		}
	},

	"files.copy": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.WriteJSON(protocol.FilesFrame{Op: "copy", Path: p["src"], Destination: p["dst"]}); err != nil {
			return "", err
		}
		var r protocol.FilesFrame
		if err := st.ReadJSON(&r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", fmt.Errorf("%s", r.Error)
		}
		return "Copied to " + p["dst"], nil
	},

	"files.move": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.WriteJSON(protocol.FilesFrame{Op: "move", Path: p["src"], Destination: p["dst"]}); err != nil {
			return "", err
		}
		var r protocol.FilesFrame
		if err := st.ReadJSON(&r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", fmt.Errorf("%s", r.Error)
		}
		return "Moved to " + p["dst"], nil
	},

	"files.mkdir": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.WriteJSON(protocol.FilesFrame{Op: "mkdir", Path: p["path"]}); err != nil {
			return "", err
		}
		var r protocol.FilesFrame
		if err := st.ReadJSON(&r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", fmt.Errorf("%s", r.Error)
		}
		return "Created " + p["path"], nil
	},

	"files.delete": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		st, err := b.api.OpenSession(d.ID, "files")
		if err != nil {
			return "", err
		}
		defer st.Close()
		if err := st.WriteJSON(protocol.FilesFrame{Op: "delete", Paths: []string{p["path"]}}); err != nil {
			return "", err
		}
		var r protocol.FilesFrame
		if err := st.ReadJSON(&r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", fmt.Errorf("%s", r.Error)
		}
		return "Deleted " + p["path"], nil
	},

	"cfg.agent": func(_ context.Context, b *dashboard, d protocol.Device, p map[string]string) (string, error) {
		hb, _ := strconv.Atoi(p["heartbeat"])
		mon, _ := strconv.Atoi(p["monitor"])
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{
			Op: "agent.config.set",
			Config: &protocol.AgentConfig{
				HeartbeatSec: hb, MonitorSec: mon,
			},
		})
		return fmt.Sprintf("Applied (hb=%ds, mon=%ds)", hb, mon), err
	},

	"agent.restart": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		_, err := b.sysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "agent.restart"})
		return "Restart requested", err
	},

	"agent.revoke": func(_ context.Context, b *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		err := b.api.Do("POST", fmt.Sprintf("/devices/%d/revoke", d.ID), nil, nil)
		return "Revoked", err
	},

	"export.json": func(_ context.Context, _ *dashboard, d protocol.Device, _ map[string]string) (string, error) {
		raw, err := json.Marshal(d)
		if err != nil {
			return "", err
		}
		fyne.Do(func() { fyne.CurrentApp().Clipboard().SetContent(string(raw)) })
		return fmt.Sprintf("Exported %s (%d bytes)", d.Host, len(raw)), nil
	},
}

func openBulkSource(local string) (client.FileSource, int64, string, func() error, error) {
	if browserServer() != "" {
		uri, err := storage.ParseURI(local)
		if err != nil {
			return nil, 0, "", nil, err
		}
		src, size, closeSource, err := openBrowserFile(uri)
		return src, size, uri.Name(), closeSource, err
	}
	src, err := os.Open(local)
	if err != nil {
		return nil, 0, "", nil, err
	}
	stat, err := src.Stat()
	if err != nil {
		src.Close()
		return nil, 0, "", nil, err
	}
	if stat.IsDir() {
		src.Close()
		return nil, 0, "", nil, fmt.Errorf("select a file, not a directory")
	}
	return src, stat.Size(), filepath.Base(local), src.Close, nil
}
