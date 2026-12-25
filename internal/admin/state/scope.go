package state

import (
	"sync"

	"fyne.io/fyne/v2"
)

type ViewScope struct {
	Done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	cleanup map[int]func()
	next    int
}

func NewScope() *ViewScope { return &ViewScope{Done: make(chan struct{})} }

func (s *ViewScope) Closed() bool {
	select {
	case <-s.Done:
		return true
	default:
		return false
	}
}

func (s *ViewScope) Add(cleanup func()) func() {
	s.mu.Lock()
	if s.Closed() {
		s.mu.Unlock()
		cleanup()
		return func() {}
	}
	if s.cleanup == nil {
		s.cleanup = map[int]func(){}
	}
	s.next++
	id := s.next
	s.cleanup[id] = cleanup
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.cleanup, id); s.mu.Unlock() }
}

func (s *ViewScope) Close() {
	s.once.Do(func() {
		close(s.Done)
		s.mu.Lock()
		callbacks := s.cleanup
		s.cleanup = nil
		s.mu.Unlock()
		for _, cleanup := range callbacks {
			cleanup()
		}
	})
}

func (s *ViewScope) Update(callback func()) {
	fyne.Do(func() {
		if !s.Closed() {
			callback()
		}
	})
}

type SessionView struct {
	Content fyne.CanvasObject
	Scope   *ViewScope
}
