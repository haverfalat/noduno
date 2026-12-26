package sessions

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"github.com/valyala/fasthttp"

	"noduno/internal/api/core"
	"noduno/internal/api/realtime"
	"noduno/pkg/core/events"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

func (s *Handler) adminSession(c fiber.Ctx) error {
	x := s.session(c.Params("session"))
	if x == nil || x.username != core.Current(c).Username || time.Now().After(x.expires) {
		return fiber.ErrNotFound
	}
	allowed, err := s.CanOperate(c, x.device)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if (x.kind == protocol.PortForwardSession || x.kind == protocol.VPNRoutesSession) &&
		!s.EvaluatePermission(core.Current(c).Username, permissions.SessionPermission(x.kind), permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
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
	digest := core.Bearer(c)
	web := fiber.Locals[[]byte](c, core.WebSessionDigestKey) != nil
	webJSON := web && strings.Contains(c.Get("Sec-WebSocket-Protocol"), webJSONProto)
	adminNDP2 := (web && !webJSON) || c.Get(transport.ProtoHeader) == transport.ProtoValue
	adminDirect := !web && adminNDP2 && c.Get(transport.DirectHeader) == transport.DirectValue && directEligibleKind(x.kind)
	if adminDirect {
		c.Set(transport.DirectHeader, transport.DirectValue)
	}
	var upgrade websocket.FastHTTPUpgrader
	if web {
		upgrade.CheckOrigin = func(*fasthttp.RequestCtx) bool { return true }
	}
	if webJSON {
		upgrade.Subprotocols = []string{webJSONProto}
	} else if web {
		upgrade.Subprotocols = []string{transport.ProtoValue}
	}
	return upgrade.Upgrade(c.RequestCtx(), func(admin *websocket.Conn) {
		transport.Global.SessionOpened()
		defer transport.Global.SessionClosed()
		defer admin.Close()
		defer func() { close(x.finished); s.store.Lock(); delete(s.store.items, x.id); s.store.Unlock() }()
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
		extractFrame := func(raw []byte) (jsonPayload []byte, binPayload []byte, isNDP2 bool) {
			if !transport.IsNDP2(raw) {
				return raw, nil, false
			}
			f, err := transport.DecodeFrame(raw, nil)
			if err != nil {
				return nil, nil, true
			}
			if f.Flags&transport.FlagBinary != 0 {
				return nil, f.Payload, true
			}
			payload := f.Payload
			if f.Flags&transport.FlagCompressedZstd != 0 {
				p, err := transport.Decompress(payload)
				if err != nil {
					return nil, nil, true
				}
				payload = p
			}
			return payload, nil, true
		}
		copyFrames := func(dst, src *websocket.Conn, audit bool, dstNDP2 bool) {
			defer func() { done <- struct{}{} }()
			src.SetReadLimit(transport.MaxPayloadSize + transport.HeaderSize + 64)
			var scratch []byte
			for {
				var kind int
				var data []byte
				var err error
				if dstNDP2 && (x.kind == "files" || (audit && x.kind == "sysmgmt") || (!audit && (x.kind == "screen" || x.kind == "camera" || x.kind == "audio"))) {
					var forwarded bool
					kind, data, forwarded, err = realtime.RelayChunk(dst, src, x.kind, &scratch)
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
				jsonBytes, binBytes, isNDP2 := extractFrame(data)
				if kind == websocket.BinaryMessage && !isNDP2 {
					binBytes = data
					jsonBytes = nil
				}
				if len(jsonBytes) > 0 && (x.kind == protocol.PortForwardSession || x.kind == protocol.VPNRoutesSession || x.kind == "audio" || x.kind == "terminal" || x.kind == "camera") {
					s.auditLiveSessionFrame(x, audit, jsonBytes)
				}
				if len(jsonBytes) > 0 && x.kind == "screen" {
					var sf protocol.ScreenFrame
					if json.Unmarshal(jsonBytes, &sf) == nil {
						if audit && sf.Kind == "config" {
							s.RecordEvent(core.AuditInput{
								Username: x.username, Device: x.device, Action: "remote_desktop.config", Session: x.id,
								Category: events.CatRemoteDesktop, Severity: events.SevInfo,
								Metadata: map[string]any{"display": sf.Display, "layout": sf.Layout, "fps": sf.FPS, "quality": sf.Quality},
							})
						} else if !audit && sf.Kind == "error" {
							s.RecordEvent(core.AuditInput{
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
								s.RecordEvent(core.AuditInput{
									Username: x.username, Device: x.device, Action: "popup.send " + title, Session: x.id,
									Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
								})
							case "clip.get", "clip.set", "clip.clear":
								s.RecordEvent(core.AuditInput{
									Username: x.username, Device: x.device, Action: "clipboard." + strings.TrimPrefix(op.Op, "clip."), Session: x.id,
									Category: events.CatClipboard, RequestID: op.ID, TraceID: x.id,
									Metadata: map[string]any{"bytes": len(op.ClipText), "redacted": true},
								})
							case "loc.get":
								s.RecordEvent(core.AuditInput{
									Username: x.username, Device: x.device, Action: "location.get", Session: x.id,
									Category: events.CatLocation, RequestID: op.ID, TraceID: x.id,
									Metadata: map[string]any{"stage": "request"},
								})
							default:
								if op.Op != "" {
									s.RecordEvent(core.AuditInput{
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
							s.RecordEvent(core.AuditInput{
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
							s.RecordEvent(core.AuditInput{
								Username: x.username, Device: x.device, Action: "popup.response " + detail, Session: x.id,
								Category: events.CatNotifications, RequestID: op.ID, TraceID: x.id,
							})
						} else if op.Op != "" && op.Op != "clip.get" && op.Op != "clip.set" && op.Op != "clip.clear" {
							res := "ok"
							if op.Error != "" {
								res = "error"
							}
							s.RecordEvent(core.AuditInput{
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
						s.RecordEvent(core.AuditInput{
							Username: x.username, Device: x.device, Action: action, Session: x.id,
							Category: events.CatFiles,
							Metadata: map[string]any{"op": operation.Op, "path": operation.Path, "destination": operation.Destination, "offset": operation.Offset, "total": operation.Total},
						})
					} else if !audit && (operation.Error != "" || (operation.Done && len(operation.Data) == 0)) {
						res := "ok"
						if operation.Error != "" {
							res = "error"
						}
						s.RecordEvent(core.AuditInput{
							Username: x.username, Device: x.device, Action: "file.response", Session: x.id,
							Result: res, ErrText: operation.Error, Category: events.CatFiles,
							Metadata: map[string]any{"entries": len(operation.Entries), "done": operation.Done, "total": operation.Total},
						})
					}
				}

				outKind, outData := kind, data
				if isNDP2 && !dstNDP2 {
					if len(jsonBytes) > 0 {
						outKind = websocket.TextMessage
						outData = jsonBytes
					} else if len(binBytes) > 0 {
						outKind = websocket.BinaryMessage
						outData = binBytes
					}
				} else if !isNDP2 && dstNDP2 && len(data) > 0 {
					msgType := byte(transport.MsgData)
					flags := byte(transport.FlagJSON)
					if kind == websocket.BinaryMessage {
						msgType = transport.MsgStreamChunk
						flags = transport.FlagBinary
					}
					if wire, err := transport.EncodeFrame(transport.Frame{
						Version: transport.ProtocolVersion,
						Type:    msgType,
						Flags:   flags,
						Payload: data,
					}, nil); err == nil {
						outKind = websocket.BinaryMessage
						outData = wire
					}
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
		defer s.DB.Exec("insert into audit(username,device,action,session) values(?,?,?,?)", x.username, x.device, "session.close."+x.kind, x.id)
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
				err := s.DB.Raw(`select exists(select 1 from sessions s join users u using(username)
     where s.digest=? and s.expires>now() and u.status='active')`, digest).Scan(&sessionActive).Error
				if err != nil || !sessionActive || time.Now().After(x.expires) {
					return
				}
				if sp := permissions.SessionPermission(x.kind); sp != "" {
					if !s.EvaluatePermission(x.username, sp, permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
						return
					}
				} else if !s.EvaluatePermission(x.username, permissions.PermDevicesManage, permissions.ScopeDevice, strconv.FormatInt(x.device, 10)).Allowed {
					return
				}

			}
		}
	})
}
