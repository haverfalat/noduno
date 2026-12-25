package realtime

import (
	"sync"

	"github.com/fasthttp/websocket"
)

type Presence struct {
	mu   sync.RWMutex
	live map[int64]*websocket.Conn
}

func NewPresence() *Presence {
	return &Presence{live: make(map[int64]*websocket.Conn)}
}

func (p *Presence) Online(id int64) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.live[id] != nil
}

func (p *Presence) Replace(id int64, conn *websocket.Conn) {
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

func (p *Presence) ClearIfMatch(id int64, conn *websocket.Conn) {
	p.mu.Lock()
	if p.live[id] == conn {
		delete(p.live, id)
	}
	p.mu.Unlock()
}
