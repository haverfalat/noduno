package realtime

import (
	"sync"
	"time"
)

type Changes struct {
	mu        sync.Mutex
	version   uint64
	inventory chan struct{}
	audio     map[int64]chan struct{}
}

func NewChanges() *Changes {
	return &Changes{
		version:   uint64(time.Now().UnixNano()),
		inventory: make(chan struct{}),
		audio:     make(map[int64]chan struct{}),
	}
}

func (n *Changes) Notify() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.version++
	close(n.inventory)
	n.inventory = make(chan struct{})
}

func (n *Changes) Snapshot() (uint64, <-chan struct{}) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.version, n.inventory
}

func (n *Changes) Version() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.version
}

func (n *Changes) WakeAudio(id int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if waiting := n.audio[id]; waiting != nil {
		close(waiting)
		delete(n.audio, id)
	}
}

func (n *Changes) RegisterAudio(id int64) (chan struct{}, func()) {
	n.mu.Lock()
	ready := n.audio[id]
	if ready == nil {
		ready = make(chan struct{})
		n.audio[id] = ready
	}
	n.mu.Unlock()
	return ready, func() {
		n.mu.Lock()
		if n.audio[id] == ready {
			delete(n.audio, id)
		}
		n.mu.Unlock()
	}
}
