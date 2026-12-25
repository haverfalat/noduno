package realtime

import (
	"errors"
	"sync"
	"time"

	"noduno/pkg/protocol"
)

const PollWait = 10 * time.Second

var (
	ErrOffline = errors.New("device offline")
	ErrTimeout = errors.New("device did not respond")
)

type AgentConn struct {
	ID      int64
	Outbox  chan protocol.Command
	Results sync.Map
	mu      sync.Mutex
	last    time.Time
}

func (a *AgentConn) Touch() {
	a.mu.Lock()
	a.last = time.Now()
	a.mu.Unlock()
}

func (a *AgentConn) Since() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.last)
}

type Hub struct {
	mu     sync.Mutex
	agents map[int64]*AgentConn
}

func NewHub() *Hub {
	return &Hub{agents: make(map[int64]*AgentConn)}
}

func (h *Hub) Conn(id int64) *AgentConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.agents[id]
	if a == nil {
		a = &AgentConn{ID: id, Outbox: make(chan protocol.Command, 32)}
		h.agents[id] = a
	}
	return a
}

func (h *Hub) Online(id int64) bool {
	h.mu.Lock()
	a := h.agents[id]
	h.mu.Unlock()
	return a != nil && a.Since() < 45*time.Second
}

func (h *Hub) Drop(id int64) {
	h.mu.Lock()
	delete(h.agents, id)
	h.mu.Unlock()
}

func (h *Hub) Wait(id int64) (protocol.Command, bool) {
	a := h.Conn(id)
	a.Touch()
	t := time.NewTimer(PollWait)
	defer t.Stop()
	select {
	case cmd := <-a.Outbox:
		return cmd, true
	case <-t.C:
		return protocol.Command{}, false
	}
}

func (h *Hub) Dispatch(id int64, cmd protocol.Command, wait time.Duration) (protocol.Result, error) {
	a := h.Conn(id)
	ch := make(chan protocol.Result, 1)
	a.Results.Store(cmd.ID, ch)
	defer a.Results.Delete(cmd.ID)
	select {
	case a.Outbox <- cmd:
	case <-time.After(2 * time.Second):
		return protocol.Result{}, ErrOffline
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-t.C:
		return protocol.Result{}, ErrTimeout
	}
}

func (h *Hub) Deliver(id int64, r protocol.Result) {
	a := h.Conn(id)
	a.Touch()
	if ch, ok := a.Results.Load(r.ID); ok {
		select {
		case ch.(chan protocol.Result) <- r:
		default:
		}
	}
}
