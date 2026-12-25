package sessions

import (
	"encoding/json"
	"noduno/internal/api/core"
	"strconv"
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/capabilities"
	"noduno/pkg/core/events"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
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

func (s *Handler) createSession(c fiber.Ctx) error {
	return s.createRemoteSession(c, false)
}

func (s *Handler) createRemoteSession(c fiber.Ctx, web bool) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.CanOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if !s.Presence.Online(id) {
		return fiber.NewError(409, "Device offline")
	}
	var kind string
	if !core.ReadJSON(c, &kind) || !validSessionKind(kind) {
		return fiber.ErrBadRequest
	}

	if sessionPerm := permissions.SessionPermission(kind); sessionPerm != "" {
		dec := s.EvaluatePermission(core.Current(c).Username, sessionPerm, permissions.ScopeDevice, strconv.FormatInt(id, 10))
		if !dec.Allowed {
			s.RecordEvent(core.AuditInput{
				Username: core.Current(c).Username, Device: id, Action: "session.denied." + kind,
				Result: "denied", ErrText: dec.Reason, Category: events.CatAuth, Severity: events.SevWarn,
			})
			return fiber.NewError(403, dec.Reason)
		}
	}
	x := &remoteSession{id: protocol.NewID(), username: core.Current(c).Username, device: id, kind: kind, ready: make(chan struct{}), finished: make(chan struct{}), joined: make(chan struct{}), created: time.Now(), expires: time.Now().Add(8 * time.Hour)}
	s.store.Lock()
	defer s.store.Unlock()
	const maxConcurrentSessionsPerDevice = 128
	count := 0
	for key, item := range s.store.items {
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
			delete(s.store.items, key)
		} else if item.device == id {
			count++
		}
	}
	if count >= maxConcurrentSessionsPerDevice {
		return fiber.NewError(429, "Maximum concurrent sessions reached")
	}
	if err := s.DB.Exec("insert into audit(username,device,action,session) values(?,?,?,?)", x.username, id, "session.create."+kind, x.id).Error; err != nil {
		return err
	}
	if web {
		setWebSessionCookie(c, x)
	}
	s.store.items[x.id] = x
	return c.JSON(protocol.SessionTicket{ID: x.id, Kind: kind})
}
func (s *Handler) nextSession(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		s.store.Lock()
		var ticket protocol.SessionTicket
		for _, x := range s.store.items {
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
		s.store.Unlock()
		if ticket.ID != "" || time.Now().After(deadline) {
			return c.JSON(ticket)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
func (s *Handler) session(id string) *remoteSession {
	s.store.Lock()
	defer s.store.Unlock()
	return s.store.items[id]
}
func (s *Handler) agentSession(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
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
