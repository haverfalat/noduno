package api

import (
	"strconv"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
)

// Notifications only invalidate cached state. Every read still checks permissions.
type changes struct {
	mu        sync.Mutex
	version   uint64
	inventory chan struct{}
	audio     map[int64]chan struct{}
}

func newChanges() *changes {
	return &changes{version: uint64(time.Now().UnixNano()), inventory: make(chan struct{}), audio: make(map[int64]chan struct{})}
}

func (n *changes) notify() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.version++
	close(n.inventory)
	n.inventory = make(chan struct{})
}

func (s server) notifyAfter(handler fiber.Handler) fiber.Handler {
	return func(c fiber.Ctx) error {
		if err := handler(c); err != nil {
			return err
		}
		s.changes.notify()
		return nil
	}
}

func (s server) inventoryChanges(c fiber.Ctx) error {
	n := s.changes
	since, _ := strconv.ParseUint(c.Query("since"), 10, 64)
	n.mu.Lock()
	version, ready := n.version, n.inventory
	n.mu.Unlock()
	if since == version {
		select {
		case <-ready:
			n.mu.Lock()
			version = n.version
			n.mu.Unlock()
		case <-time.After(8 * time.Second):
		}
	}
	return c.JSON(version)
}

func (n *changes) wakeAudio(id int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if waiting := n.audio[id]; waiting != nil {
		close(waiting)
		delete(n.audio, id)
	}
}

func (s server) audioChanges(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	n := s.changes
	n.mu.Lock()
	ready := n.audio[id]
	if ready == nil {
		ready = make(chan struct{})
		n.audio[id] = ready
	}
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		if n.audio[id] == ready {
			delete(n.audio, id)
		}
		n.mu.Unlock()
	}()
	// Register before checking the queue to cover changes between requests.
	var pending bool
	if err := s.db.Raw("select exists(select 1 from audio_settings where device=? and expires>now())", id).Scan(&pending).Error; err != nil {
		return err
	}
	if !pending {
		select {
		case <-ready:
			pending = true
		case <-time.After(7 * time.Second):
		}
	}
	return c.JSON(pending)
}
