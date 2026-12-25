package sessions

import (
	"github.com/gofiber/fiber/v3"
	"noduno/internal/api/core"
)

type Handler struct {
	*core.Env
	store *sessions
}

func New(env *core.Env) *Handler {
	return &Handler{
		Env:   env,
		store: &sessions{items: make(map[string]*remoteSession)},
	}
}

func (s *Handler) Create(c fiber.Ctx) error      { return s.createSession(c) }
func (s *Handler) Next(c fiber.Ctx) error        { return s.nextSession(c) }
func (s *Handler) AgentSocket(c fiber.Ctx) error { return s.agentSession(c) }
func (s *Handler) AdminSocket(c fiber.Ctx) error { return s.adminSession(c) }
func (s *Handler) RegisterWebAdmin(app *fiber.App, dir string) {
	s.registerWebAdmin(app, dir)
}

func (s *Handler) CloseDeviceSessions(deviceID int64) {
	s.store.Lock()
	var victims []*remoteSession
	for _, x := range s.store.items {
		if x.device == deviceID {
			victims = append(victims, x)
		}
	}
	s.store.Unlock()
	for _, x := range victims {
		x.mu.Lock()
		if x.agent != nil {
			_ = x.agent.Close()
		}
		x.mu.Unlock()
	}
}
