package activity

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"noduno/internal/agent/collector"
	"noduno/internal/agent/ipc"
	"noduno/internal/agent/screen"
	"noduno/pkg/core/events"
)

type sessSnap struct {
	username string
	state    string
	active   bool
}

type remoteConnSnap struct {
	service string
	raddr   string
	rport   uint32
	lport   uint32
}

type sessionMonitor struct {
	lastSessions map[uint32]sessSnap
	lastRemote   map[string]remoteConnSnap
	isIdle       bool
	idleStart    time.Time
	clipInit     bool
	lastClipHash string
	lastClipAt   time.Time
}

func newSessionMonitor() *sessionMonitor {
	return &sessionMonitor{
		lastSessions: snapshotSessions(),
		lastRemote:   snapshotInboundRemote(),
	}
}

func (m *sessionMonitor) tickSessions(emit eventEmitFn) {
	cur := snapshotSessions()
	diffSessions(m.lastSessions, cur, emit)
	m.lastSessions = cur

	// User idle / active transition (threshold: 5 minutes)
	if !screen.IsHeadless() {
		idle := idleDuration()
		if !m.isIdle && idle >= 5*time.Minute {
			m.isIdle = true
			m.idleStart = time.Now().Add(-idle)
			emit("session.idle", currentUsername(), events.SevInfo, map[string]any{
				"username": currentUsername(), "idle_sec": int64(idle.Seconds()),
			})
		} else if m.isIdle && idle < 30*time.Second {
			dur := int64(time.Since(m.idleStart).Seconds())
			m.isIdle = false
			emit("session.active", currentUsername(), events.SevInfo, map[string]any{
				"username": currentUsername(), "was_idle_sec": dur,
			})
		}
	}

	// Inbound SSH / RDP / VNC sessions
	curRemote := snapshotInboundRemote()
	for k, rc := range curRemote {
		if _, existed := m.lastRemote[k]; !existed {
			emit("session.remote.connected", fmt.Sprintf("%s from %s", rc.service, rc.raddr), events.SevInfo, map[string]any{
				"service": rc.service, "remote_ip": rc.raddr, "remote_port": rc.rport, "local_port": rc.lport,
			})
		}
	}
	for k, rc := range m.lastRemote {
		if _, exists := curRemote[k]; !exists {
			emit("session.remote.disconnected", fmt.Sprintf("%s from %s", rc.service, rc.raddr), events.SevInfo, map[string]any{
				"service": rc.service, "remote_ip": rc.raddr, "remote_port": rc.rport, "local_port": rc.lport,
			})
		}
	}
	m.lastRemote = curRemote
}

func (m *sessionMonitor) tickClipboard(emit eventEmitFn) {
	if screen.IsHeadless() || time.Since(m.lastClipAt) < 1500*time.Millisecond {
		return
	}
	m.lastClipAt = time.Now()
	text, err := screen.ReadClipboardText()
	if err != nil {
		return
	}
	trimmed := strings.TrimSpace(text)
	if !m.clipInit {
		m.clipInit = true
		if trimmed != "" {
			sum := sha256.Sum256([]byte(text))
			m.lastClipHash = hex.EncodeToString(sum[:8])
		}
		return
	}
	if trimmed == "" {
		return
	}
	sum := sha256.Sum256([]byte(text))
	hash := hex.EncodeToString(sum[:8])
	if hash == m.lastClipHash {
		return
	}
	m.lastClipHash = hash
	app, title := collector.GetActiveWindowTitle()
	preview := strings.ReplaceAll(trimmed, "\r\n", " ")
	preview = strings.ReplaceAll(preview, "\n", " ")
	if len(preview) > 200 {
		preview = preview[:200] + "..."
	}
	label := app
	if label == "" {
		label = "clipboard"
	}
	emit("clipboard.copied", fmt.Sprintf("%s (%d chars)", label, len(text)), events.SevInfo, map[string]any{
		"app":          app,
		"window_title": title,
		"username":     currentUsername(),
		"length":       len(text),
		"sha256_short": hash,
		"preview":      preview,
	})
}

func snapshotSessions() map[uint32]sessSnap {
	out := map[uint32]sessSnap{}
	sessions, _ := ipc.CollectSessionReport()
	for _, s := range sessions {
		out[s.SessionID] = sessSnap{
			username: s.Username,
			state:    s.State,
			active:   s.Active,
		}
	}
	return out
}

func diffSessions(prev, cur map[uint32]sessSnap, emit eventEmitFn) {
	for id, c := range cur {
		p, existed := prev[id]
		if !existed {
			if c.username != "" {
				emit("session.login", c.username, events.SevInfo, map[string]any{
					"session_id": id, "username": c.username, "state": c.state,
				})
			}
			continue
		}
		if c.state != p.state {
			act := "session.state_changed"
			switch strings.ToLower(c.state) {
			case "locked", "login_screen":
				act = "session.locked"
			case "active":
				if strings.EqualFold(p.state, "locked") || strings.EqualFold(p.state, "login_screen") || strings.EqualFold(p.state, "disconnected") {
					act = "session.unlocked"
				}
			case "disconnected":
				act = "session.disconnected"
			}
			emit(act, c.username, events.SevInfo, map[string]any{
				"session_id": id, "username": c.username, "prev_state": p.state, "state": c.state,
			})
		}
	}
	for id, p := range prev {
		if _, exists := cur[id]; !exists && p.username != "" {
			emit("session.logout", p.username, events.SevInfo, map[string]any{
				"session_id": id, "username": p.username,
			})
		}
	}
}

func snapshotInboundRemote() map[string]remoteConnSnap {
	out := map[string]remoteConnSnap{}
	conns, err := gnet.Connections("tcp")
	if err != nil {
		return out
	}
	for _, c := range conns {
		if c.Status != "ESTABLISHED" || c.Raddr.IP == "" {
			continue
		}
		svc := ""
		switch c.Laddr.Port {
		case 22:
			svc = "ssh"
		case 3389:
			svc = "rdp"
		case 5900, 5901:
			svc = "vnc"
		default:
			continue
		}
		key := fmt.Sprintf("%s:%s:%d", svc, c.Raddr.IP, c.Raddr.Port)
		out[key] = remoteConnSnap{
			service: svc,
			raddr:   c.Raddr.IP,
			rport:   c.Raddr.Port,
			lport:   c.Laddr.Port,
		}
	}
	return out
}
