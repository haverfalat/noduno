package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"noduno/internal/capabilities"
	"noduno/internal/events"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
	"noduno/internal/transport"
)

type remoteSession struct {
	finished, joined         chan struct{}
	claimed, dispatched      bool
	agentNDP2, adminNDP2     bool
	agentDirect, adminDirect bool
	id, username, kind       string
	device                   int64
	created, expires         time.Time
	ready                    chan struct{}
	agent                    *websocket.Conn
	webKey, webLoginDigest   []byte
	mu                       sync.Mutex
}

func directEligibleKind(kind string) bool {
	return kind == "screen" || kind == "camera" || kind == "audio" || kind == "files"
}

func writeDirectSignal(conn *websocket.Conn, msgType string) error {
	raw, _ := json.Marshal(map[string]string{"type": msgType})
	wire, err := transport.EncodeFrame(transport.Frame{
		Version: transport.ProtocolVersion,
		Type:    transport.MsgHandshake,
		Flags:   transport.FlagJSON,
		Payload: raw,
	}, nil)
	if err != nil {
		return err
	}
	return conn.WriteMessage(websocket.BinaryMessage, wire)
}

type sessions struct {
	sync.Mutex
	items map[string]*remoteSession
}

func validSessionKind(kind string) bool {
	return capabilities.ValidSessionKind(kind)
}

func (s server) createSession(c fiber.Ctx) error {
	return s.createRemoteSession(c, false)
}

func (s server) createRemoteSession(c fiber.Ctx, web bool) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if !s.presence.online(id) {
		return fiber.NewError(409, "Device offline")
	}
	var kind string
	if !read(c, &kind) || !validSessionKind(kind) {
		return fiber.ErrBadRequest
	}
	// Enforce centralized IAM permission for sensitive remote session kinds.
	if sessionPerm := permissions.SessionPermission(kind); sessionPerm != "" {
		dec := s.evaluatePermission(current(c).Username, sessionPerm, permissions.ScopeDevice, strconv.FormatInt(id, 10))
		if !dec.Allowed {
			s.recordEvent(auditInput{
				Username: current(c).Username, Device: id, Action: "session.denied." + kind,
				Result: "denied", ErrText: dec.Reason, Category: events.CatAuth, Severity: events.SevWarn,
			})
			return fiber.NewError(403, dec.Reason)
		}
	}
	x := &remoteSession{id: protocol.NewID(), username: current(c).Username, device: id, kind: kind, ready: make(chan struct{}), finished: make(chan struct{}), joined: make(chan struct{}), created: time.Now(), expires: time.Now().Add(8 * time.Hour)}
	s.sessions.Lock()
	defer s.sessions.Unlock()
	const maxConcurrentSessionsPerDevice = 128
	count := 0
	for key, item := range s.sessions.items {
		finished := false
		select {
		case <-item.finished:
			finished = true
		default:
		}
		item.mu.Lock()
		expired := finished || time.Now().After(item.expires) || (!item.claimed && time.Since(item.created) > time.Minute)
		item.mu.Unlock()
		if expired {
			delete(s.sessions.items, key)
		} else if item.device == id {
			count++
		}
	}
	if count >= maxConcurrentSessionsPerDevice {
		return fiber.NewError(429, "Maximum concurrent sessions reached")
	}
	if err := s.db.Exec("insert into audit(username,device,action,session) values(?,?,?,?)", x.username, id, "session.create."+kind, x.id).Error; err != nil {
		return err
	}
	if web {
		setWebSessionCookie(c, x)
	}
	s.sessions.items[x.id] = x
	return c.JSON(protocol.SessionTicket{ID: x.id, Kind: kind})
}
func (s server) nextSession(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		s.sessions.Lock()
		var ticket protocol.SessionTicket
		for _, x := range s.sessions.items {
			x.mu.Lock()
			if x.device == id && time.Now().Before(x.expires) && x.agent == nil && !x.dispatched {
				x.dispatched = true
				ticket = protocol.SessionTicket{ID: x.id, Kind: x.kind}
			}
			x.mu.Unlock()
			if ticket.ID != "" {
				break
			}
		}
		s.sessions.Unlock()
		if ticket.ID != "" || time.Now().After(deadline) {
			return c.JSON(ticket)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
func (s server) session(id string) *remoteSession {
	s.sessions.Lock()
	defer s.sessions.Unlock()
	return s.sessions.items[id]
}
func (s server) agentSession(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	x := s.session(c.Params("session"))
	if x == nil || x.device != id || time.Now().After(x.expires) {
		return fiber.ErrNotFound
	}
	agentNDP2 := c.Get(transport.ProtoHeader) == transport.ProtoValue
	agentDirect := agentNDP2 && c.Get(transport.DirectHeader) == transport.DirectValue && directEligibleKind(x.kind)
	if agentDirect {
		c.Set(transport.DirectHeader, transport.DirectValue)
	}
	var upgrade websocket.FastHTTPUpgrader
	return upgrade.Upgrade(c.RequestCtx(), func(conn *websocket.Conn) {
		x.mu.Lock()
		if x.agent != nil {
			x.mu.Unlock()
			conn.Close()
			return
		}
		x.agent = conn
		x.agentNDP2 = agentNDP2
		x.agentDirect = agentDirect
		close(x.ready)
		x.mu.Unlock()
		// The admin side owns reads and lifetime after pairing.
		select {
		case <-x.joined:
		case <-time.After(time.Minute):
			conn.Close()
			return
		}
		select {
		case <-x.finished:
		case <-time.After(8 * time.Hour):
		}
		conn.Close()
	})
}
func (s server) adminSession(c fiber.Ctx) error {
	x := s.session(c.Params("session"))
	if x == nil || x.username != current(c).Username || time.Now().After(x.expires) {
		return fiber.ErrNotFound
	}
	allowed, err := s.canOperate(c, x.device)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if (x.kind == protocol.PortForwardSession || x.kind == protocol.VPNRoutesSession) &&
		!s.evaluatePermission(current(c).Username, permissions.SessionPermission(x.kind), permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
		return fiber.ErrForbidden
	}
	if !websocket.FastHTTPIsWebSocketUpgrade(c.RequestCtx()) {
		return fiber.ErrUpgradeRequired
	}
	x.mu.Lock()
	if x.claimed {
		x.mu.Unlock()
		return fiber.ErrConflict
	}
	x.claimed = true
	x.mu.Unlock()
	digest := bearer(c)
	web := fiber.Locals[[]byte](c, webSessionDigest) != nil
	adminNDP2 := web || c.Get(transport.ProtoHeader) == transport.ProtoValue
	adminDirect := !web && adminNDP2 && c.Get(transport.DirectHeader) == transport.DirectValue && directEligibleKind(x.kind)
	if adminDirect {
		c.Set(transport.DirectHeader, transport.DirectValue)
	}
	var upgrade websocket.FastHTTPUpgrader
	if web {
		upgrade.Subprotocols = []string{transport.ProtoValue}
	}
	return upgrade.Upgrade(c.RequestCtx(), func(admin *websocket.Conn) {
		transport.Global.SessionOpened()
		defer transport.Global.SessionClosed()
		defer admin.Close()
		defer func() { close(x.finished); s.sessions.Lock(); delete(s.sessions.items, x.id); s.sessions.Unlock() }()
		select {
		case <-x.ready:
		case <-time.After(30 * time.Second):
			return
		}
		x.mu.Lock()
		x.adminNDP2 = adminNDP2
		x.adminDirect = adminDirect
		agentNDP2 := x.agentNDP2
		agentDirect := x.agentDirect
		x.mu.Unlock()
		close(x.joined)

		agent := x.agent
		defer agent.Close()
		// Signal direct upgrade eligibility deterministically without any read timeout on either side.
		if adminDirect && agentDirect {
			_ = writeDirectSignal(agent, "direct_go")
			_ = writeDirectSignal(admin, "direct_go")
		} else {
			if adminDirect {
				_ = writeDirectSignal(admin, "direct_no")
			}
			if agentDirect {
				_ = writeDirectSignal(agent, "direct_no")
			}
		}
		done := make(chan struct{}, 2)
		for _, conn := range []*websocket.Conn{admin, agent} {
			conn.SetReadDeadline(time.Now().Add(30 * time.Second))
			conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(30 * time.Second)) })
		}
		extractJSON := func(raw []byte) ([]byte, bool) {
			if !transport.IsNDP2(raw) {
				return raw, false
			}
			f, err := transport.DecodeFrame(raw, nil)
			if err != nil {
				return nil, true
			}
			// Fast path: raw binary media chunks (screen/camera) bypass JSON inspection completely.
			if f.Flags&transport.FlagBinary != 0 {
				return nil, true
			}
			payload := f.Payload
			if f.Flags&transport.FlagCompressedZstd != 0 {
				p, err := transport.Decompress(payload)
				if err != nil {
					return nil, true
				}
				payload = p
			}
			return payload, true
		}
		copyFrames := func(dst, src *websocket.Conn, audit bool, dstNDP2 bool) {
			defer func() { done <- struct{}{} }()
			src.SetReadLimit(transport.MaxPayloadSize + transport.HeaderSize + 64)
			var scratch []byte
			for {
				var kind int
				var data []byte
				var err error
				if dstNDP2 && (x.kind == "files" || (!audit && (x.kind == "screen" || x.kind == "camera" || x.kind == "audio"))) {
					var forwarded bool
					kind, data, forwarded, err = relayChunk(dst, src, x.kind, &scratch)
					if forwarded && err == nil {
						continue
					}
				} else {
					kind, data, err = src.ReadMessage()
				}
				if err != nil {
					return
				}
				transport.Global.RecordRX(len(data))
				jsonBytes, isNDP2 := extractJSON(data)
				if len(jsonBytes) > 0 && (x.kind == protocol.PortForwardSession || x.kind == protocol.VPNRoutesSession || x.kind == "audio" || x.kind == "terminal" || x.kind == "camera") {
					s.auditLiveSessionFrame(x, audit, jsonBytes)
				}
				if len(jsonBytes) > 0 && x.kind == "screen" {
					var sf protocol.ScreenFrame
					if json.Unmarshal(jsonBytes, &sf) == nil {
						if audit && sf.Kind == "config" {
							s.recordEvent(auditInput{
								Username: x.username, Device: x.device, Action: "remote_desktop.config", Session: x.id,
								Category: events.CatRemoteDesktop, Severity: events.SevInfo,
								Metadata: map[string]any{"display": sf.Display, "layout": sf.Layout, "fps": sf.FPS, "quality": sf.Quality},
							})
						} else if !audit && sf.Kind == "error" {
							s.recordEvent(auditInput{
								Username: x.username, Device: x.device, Action: "remote_desktop.response", Session: x.id,
								Result: "error", ErrText: sf.Error, Category: events.CatRemoteDesktop, Severity: events.SevWarn,
							})
						}
					}
				}
				if len(jsonBytes) > 0 && x.kind == "sysmgmt" {
					var op protocol.SysMgmtFrame
					if json.Unmarshal(jsonBytes, &op) == nil {
						if audit {
							switch op.Op {
							case "ui.popup":
								title := ""
								if op.Popup != nil {
									title = op.Popup.Title
								}
								s.recordEvent(auditInput{
									Username: x.username, Device: x.device, Action: "popup.send " + title, Session: x.id,
									Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
								})
							case "clip.get", "clip.set", "clip.clear":
								s.recordEvent(auditInput{
									Username: x.username, Device: x.device, Action: "clipboard." + strings.TrimPrefix(op.Op, "clip."), Session: x.id,
									Category: events.CatClipboard, RequestID: op.ID, TraceID: x.id,
									Metadata: map[string]any{"bytes": len(op.ClipText), "redacted": true},
								})
							case "loc.get":
								s.recordEvent(auditInput{
									Username: x.username, Device: x.device, Action: "location.get", Session: x.id,
									Category: events.CatLocation, RequestID: op.ID, TraceID: x.id,
									Metadata: map[string]any{"stage": "request"},
								})
							default:
								if op.Op != "" {
									s.recordEvent(auditInput{
										Username: x.username, Device: x.device, Action: "sysmgmt." + op.Op + " " + op.Service + op.Path + op.DriveID + op.PowerAction + op.DiagTarget, Session: x.id,
										Category: events.CatSysMgmt, RequestID: op.ID, TraceID: x.id,
										Metadata: map[string]any{"op": op.Op, "service": op.Service, "path": op.Path, "pid": op.PID},
									})
								}
							}
						} else if op.Op == "loc.get" && op.Location != nil {
							res := "ok"
							if !op.Location.Available {
								res = "unavailable"
							}
							s.recordEvent(auditInput{
								Username: x.username, Device: x.device, Action: "location.result", Session: x.id,
								Result: res, ErrText: op.Location.Error, Category: events.CatLocation, RequestID: op.ID, TraceID: x.id,
								Metadata: map[string]any{
									"available":         op.Location.Available,
									"provider":          op.Location.Provider,
									"source":            op.Location.Source,
									"permission_status": op.Location.PermissionStatus,
									"accuracy_m":        op.Location.AccuracyM,
									"collected_at":      op.Location.Timestamp,
								},
							})
						} else if op.Op == "ui.popup" && op.PopupRes != nil {
							detail := "clicked=" + op.PopupRes.Clicked
							if op.PopupRes.Input != "" {
								detail += " reply=" + op.PopupRes.Input
							}
							if op.PopupRes.OpenedLink {
								detail += " opened_link=true"
							}
							s.recordEvent(auditInput{
								Username: x.username, Device: x.device, Action: "popup.response " + detail, Session: x.id,
								Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
							})
						} else if op.Op != "" && op.Op != "clip.get" && op.Op != "clip.set" && op.Op != "clip.clear" {
							res := "ok"
							if op.Error != "" {
								res = "error"
							}
							s.recordEvent(auditInput{
								Username: x.username, Device: x.device, Action: "sysmgmt." + op.Op + ".response", Session: x.id,
								Result: res, ErrText: op.Error, Category: events.CatSysMgmt, RequestID: op.ID, TraceID: x.id,
								Metadata: map[string]any{
									"op":        op.Op,
									"processes": len(op.Processes),
									"services":  len(op.Services),
									"startup":   len(op.Startup),
									"tasks":     len(op.Tasks),
								},
							})
						}
					}
				}
				if len(jsonBytes) > 0 && x.kind == "files" {
					var operation protocol.FilesFrame
					if json.Unmarshal(jsonBytes, &operation) != nil {
						return
					}
					if audit && operation.Op != "" && operation.Op != "ack" {
						action := "file." + operation.Op + " " + operation.Path + " " + operation.Destination
						if len(action) > 4096 {
							return
						}
						s.recordEvent(auditInput{
							Username: x.username, Device: x.device, Action: action, Session: x.id,
							Category: events.CatFiles,
							Metadata: map[string]any{"op": operation.Op, "path": operation.Path, "destination": operation.Destination, "offset": operation.Offset, "total": operation.Total},
						})
					} else if !audit && (operation.Error != "" || (operation.Done && len(operation.Data) == 0)) {
						res := "ok"
						if operation.Error != "" {
							res = "error"
						}
						s.recordEvent(auditInput{
							Username: x.username, Device: x.device, Action: "file.response", Session: x.id,
							Result: res, ErrText: operation.Error, Category: events.CatFiles,
							Metadata: map[string]any{"entries": len(operation.Entries), "done": operation.Done, "total": operation.Total},
						})
					}
				}
				// Backward compatibility: if destination is a legacy (non-NDP2) peer and frame is NDP2, unwrap to JSON.
				outKind, outData := kind, data
				if isNDP2 && !dstNDP2 && len(jsonBytes) > 0 {
					outKind = websocket.TextMessage
					outData = jsonBytes
				}
				dst.SetWriteDeadline(time.Now().Add(15 * time.Second))
				if dst.WriteMessage(outKind, outData) != nil {
					transport.Global.RecordError()
					return
				}
				rawSz := len(jsonBytes)
				if rawSz == 0 {
					rawSz = len(outData)
				}
				transport.Global.RecordTX(len(outData), rawSz, false)
			}
		}
		go copyFrames(admin, agent, false, adminNDP2)
		go copyFrames(agent, admin, true, agentNDP2)
		finishedReaders := 0
		defer func() {
			admin.Close()
			agent.Close()
			for finishedReaders < 2 {
				<-done
				finishedReaders++
			}
		}()
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		defer s.db.Exec("insert into audit(username,device,action,session) values(?,?,?,?)", x.username, x.device, "session.close."+x.kind, x.id)
		for {
			select {
			case <-done:
				finishedReaders++
				return
			case <-tick.C:
				if admin.WriteControl(websocket.PingMessage, nil, time.Now().Add(2*time.Second)) != nil || agent.WriteControl(websocket.PingMessage, nil, time.Now().Add(2*time.Second)) != nil {
					return
				}
				var sessionActive bool
				err := s.db.Raw(`select exists(select 1 from sessions s join users u using(username)
     where s.digest=? and s.expires>now() and u.status='active')`, digest).Scan(&sessionActive).Error
				if err != nil || !sessionActive || time.Now().After(x.expires) {
					return
				}
				if sp := permissions.SessionPermission(x.kind); sp != "" {
					if !s.evaluatePermission(x.username, sp, permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
						return
					}
				} else if !s.evaluatePermission(x.username, permissions.PermDevicesManage, permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
					return
				}

			}
		}
	})
}

func (s server) auditLiveSessionFrame(x *remoteSession, fromAdmin bool, raw []byte) {
	if x.kind == protocol.PortForwardSession {
		// Transfer payloads and local service error details are excluded from audit metadata.
		if len(raw) > 1024 {
			return
		}
		var frame protocol.PortForwardFrame
		if json.Unmarshal(raw, &frame) != nil || len(frame.Data) != 0 {
			return
		}
		switch {
		case fromAdmin && frame.Kind == "open" && frame.Port > 0:
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.port_forward.open", Category: events.CatSysMgmt,
				Metadata: map[string]any{"port": frame.Port}})
		case !fromAdmin && (frame.Kind == "ready" || frame.Kind == "error"):
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.port_forward.result", Category: events.CatSysMgmt, Result: frame.Kind})
		}
		return
	}
	if x.kind == protocol.VPNRoutesSession {
		var frame protocol.VPNRoutesFrame
		if len(raw) > 16<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		switch {
		case fromAdmin && frame.Kind == "set" && frame.Settings != nil:
			if settings, err := frame.Settings.Validated(); err == nil {
				s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
					Action: "network.vpn_routes.set", Category: events.CatSysMgmt,
					Metadata: map[string]any{"exit_node": settings.ExitNode, "subnets": settings.Subnets}})
			}
		case !fromAdmin && (frame.Kind == "settings" || frame.Kind == "error"):
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "network.vpn_routes.result", Category: events.CatSysMgmt, Result: frame.Kind})
		}
		return
	}

	if x.kind == "terminal" {
		var frame protocol.TerminalFrame
		if len(raw) > 16<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		switch {
		case fromAdmin && (frame.Kind == "open" || frame.Kind == "proc.kill"):
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "terminal." + frame.Kind, Category: events.CatSysMgmt,
				Metadata: map[string]any{"user": frame.User, "context": frame.Context, "elevated": frame.Elevated, "pid": frame.PID}})
		case !fromAdmin && (frame.Kind == "exit" || frame.Kind == "error" || frame.Kind == "context"):
			res := "ok"
			if frame.Kind == "error" {
				res = "error"
			}
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "terminal." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
				Metadata: map[string]any{"exit": frame.Exit}})
		}
		return
	}
	if x.kind == "camera" {
		var frame protocol.CameraFrame
		if len(raw) > 8<<10 || json.Unmarshal(raw, &frame) != nil {
			return
		}
		if (fromAdmin && (frame.Kind == "start" || frame.Kind == "stop")) || (!fromAdmin && frame.Kind == "error") {
			res := "ok"
			if frame.Kind == "error" {
				res = "error"
			}
			s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
				Action: "camera." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
				Metadata: map[string]any{"device": frame.Device, "fps": frame.FPS, "width": frame.Width, "height": frame.Height}})
		}
		return
	}

	var frame protocol.AudioStreamFrame
	if json.Unmarshal(raw, &frame) == nil && (frame.Kind == "start" || frame.Kind == "stop" || (!fromAdmin && frame.Kind == "error")) {
		source := protocol.AudioSourceMicrophone
		if frame.Source == protocol.AudioSourceOutput {
			source = protocol.AudioSourceOutput
		}
		res := "ok"
		if frame.Kind == "error" {
			res = "error"
		}
		s.recordEvent(auditInput{Username: x.username, Device: x.device, Session: x.id,
			Action: "audio." + frame.Kind, Result: res, ErrText: frame.Error, Category: events.CatSysMgmt,
			Metadata: map[string]any{"source": source, "sample_rate": frame.SampleRate, "binary": frame.Binary}})
	}
}
