package api

import (
	"errors"
	"sync"
	"time"

	"noduno/internal/protocol"
)

// pollWait bounds one long-poll request. It must stay below the Fiber write
// timeout so an idle wait resolves with 204 before the transport gives up.
const pollWait = 10 * time.Second

var (
	errOffline = errors.New("device offline")
	errTimeout = errors.New("device did not respond")
)

// agentConn is the in-memory mailbox for one device. The agent drains outbox
// through its long-poll; results flow back through the pending map.
type agentConn struct {
	id      int64
	outbox  chan protocol.Command
	results sync.Map // command id -> chan protocol.Result
	mu      sync.Mutex
	last    time.Time
}

func (a *agentConn) touch() {
	a.mu.Lock()
	a.last = time.Now()
	a.mu.Unlock()
}

func (a *agentConn) since() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.last)
}

// hub tracks live agents. It is intentionally in-memory: a server restart
// simply waits for agents to re-poll, which they do every few seconds.
type hub struct {
	mu     sync.Mutex
	agents map[int64]*agentConn
}

func newHub() *hub {
	return &hub{agents: make(map[int64]*agentConn)}
}

func (h *hub) conn(id int64) *agentConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.agents[id]
	if a == nil {
		a = &agentConn{id: id, outbox: make(chan protocol.Command, 32)}
		h.agents[id] = a
	}
	return a
}

func (h *hub) online(id int64) bool {
	h.mu.Lock()
	a := h.agents[id]
	h.mu.Unlock()
	return a != nil && a.since() < 45*time.Second
}

func (h *hub) drop(id int64) {
	h.mu.Lock()
	delete(h.agents, id)
	h.mu.Unlock()
}

// wait blocks until the agent has a command queued or the poll window closes.
func (h *hub) wait(id int64) (protocol.Command, bool) {
	a := h.conn(id)
	a.touch()
	t := time.NewTimer(pollWait)
	defer t.Stop()
	select {
	case cmd := <-a.outbox:
		return cmd, true
	case <-t.C:
		return protocol.Command{}, false
	}
}

// dispatch queues a command and waits for the matching result.
func (h *hub) dispatch(id int64, cmd protocol.Command, wait time.Duration) (protocol.Result, error) {
	a := h.conn(id)
	ch := make(chan protocol.Result, 1)
	a.results.Store(cmd.ID, ch)
	defer a.results.Delete(cmd.ID)
	select {
	case a.outbox <- cmd:
	case <-time.After(2 * time.Second):
		return protocol.Result{}, errOffline
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-t.C:
		return protocol.Result{}, errTimeout
	}
}

// deliver routes an agent result to the waiting dispatch, if still present.
func (h *hub) deliver(id int64, r protocol.Result) bool {
	a := h.conn(id)
	v, ok := a.results.Load(r.ID)
	if !ok {
		return false
	}
	select {
	case v.(chan protocol.Result) <- r:
	default:
	}
	return true
}
