package bulk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"

	"noduno/internal/admin/remote"
	"noduno/pkg/protocol"
)

func bulkTermRun(ctx context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "terminal")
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
}

func bulkNotifyPopup(ctx context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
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
	resp, err := b.SysMgmtCallTimeout(d.ID, protocol.SysMgmtFrame{Op: "ui.popup", Popup: &req}, 3*time.Minute)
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
}

func bulkDeviceRestrict(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st := &protocol.DeviceLockState{
		InternetDisabled: p["internet_disabled"] == "true",
		ScreenLocked:     p["screen_locked"] == "true",
		InputLocked:      p["input_locked"] == "true",
		MonitorOff:       p["monitor_off"] == "true",
		LockMessage:      strings.TrimSpace(p["lock_message"]),
	}
	resp, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "lock.apply", Lock: st})
	if err != nil {
		return "", err
	}
	return remote.FormatLockSummary(resp.Lock), nil
}

func bulkDeviceDemoStop(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "demo.stop"})
	return "Screen cast stopped", err
}

func bulkWebOpen(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	rawURL := strings.TrimSpace(p["url"])
	if rawURL == "" {
		return "", fmt.Errorf("website URL is required")
	}
	title := strings.TrimSpace(p["title"])
	if title == "" {
		title = "Open Website"
	}
	autoOpen := p["auto_open"] != "false"
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{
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
}

func bulkMediaPlay(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	src := strings.TrimSpace(p["source"])
	if src == "" {
		return "", fmt.Errorf("media source is required")
	}
	vol, _ := strconv.Atoi(p["volume"])
	if vol <= 0 || vol > 100 {
		vol = 80
	}
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{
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
}

func bulkMediaStop(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.stop"})
	return "Media stopped", err
}

func bulkMediaPause(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.pause"})
	return "Media paused", err
}

func bulkMediaResume(_ context.Context, b *Handler, d protocol.Device, _ map[string]string) (string, error) {
	_, err := b.SysMgmtCall(d.ID, protocol.SysMgmtFrame{Op: "media.resume"})
	return "Media resumed", err
}

func bulkExportJSON(_ context.Context, _ *Handler, d protocol.Device, _ map[string]string) (string, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	fyne.Do(func() { fyne.CurrentApp().Clipboard().SetContent(string(raw)) })
	return fmt.Sprintf("Exported %s (%d bytes)", d.Host, len(raw)), nil
}
