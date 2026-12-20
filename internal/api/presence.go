package api

import (
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
)

type presence struct {
	mu   sync.RWMutex
	live map[int64]*websocket.Conn
}

func (p *presence) online(id int64) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.live[id] != nil
}

func (p *presence) replace(id int64, conn *websocket.Conn) {
	p.mu.Lock()
	old := p.live[id]
	if conn == nil {
		delete(p.live, id)
	} else {
		p.live[id] = conn
	}
	p.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

func (s server) presenceSocket(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	ip := c.IP()
	var upgrade websocket.FastHTTPUpgrader
	return upgrade.Upgrade(c.RequestCtx(), func(conn *websocket.Conn) {
		defer conn.Close()
		conn.SetReadLimit(1)
		connectedAt := time.Now()
		var ver string
		_ = s.db.Raw("select coalesce(version,'') from devices where id=?", id).Scan(&ver).Error
		_ = s.db.Exec("insert into connection_events(device,event,version,ip) values(?,?,?,?)", id, "connected", ver, ip).Error
		p := s.presence
		p.replace(id, conn)
		s.changes.notify()
		defer func() {
			p.mu.Lock()
			// A previous connection can finish closing after its replacement opens.
			if p.live[id] == conn {
				delete(p.live, id)
			}
			p.mu.Unlock()
			dur := int64(time.Since(connectedAt).Seconds())
			_ = s.db.Exec("insert into connection_events(device,event,duration_s,version,ip) values(?,?,?,?,?)", id, "disconnected", dur, ver, ip).Error
			s.changes.notify()
		}()
		for {
			conn.SetReadDeadline(time.Now().Add(20 * time.Second))
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage || len(data) != 0 {
				return
			}
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if conn.WriteMessage(websocket.BinaryMessage, nil) != nil {
				return
			}
		}
	})
}
