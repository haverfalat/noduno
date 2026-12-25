package auth

import (
	"crypto/rand"
	"errors"

	"github.com/gofiber/fiber/v3"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"noduno/internal/api/core"
	"noduno/pkg/protocol"
)

type Handler struct{ *core.Env }

func (s *Handler) Login(c fiber.Ctx) error {
	var in protocol.Login
	if !core.ReadJSON(c, &in) {
		return fiber.ErrBadRequest
	}
	var user core.User
	var status string
	var expired bool
	err := s.DB.Raw(`select username, password, admin, coalesce(status,'active') as status,
		(expires_at is not null and expires_at <= now()) as expired
		from users where username = ?`, in.Username).Row().Scan(&user.Username, &user.Password, &user.Admin, &status, &expired)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fiber.ErrUnauthorized
	}
	if status != "active" || expired || len(in.Password) > 72 || bcrypt.CompareHashAndPassword(user.Password, []byte(in.Password)) != nil {
		s.RecordEvent(core.AuditInput{
			Username: in.Username, Action: "auth.login.failed", Result: "denied",
			Category: "auth", Severity: "WARN", Metadata: map[string]any{"ip": c.IP(), "status": status},
		})
		return fiber.ErrUnauthorized
	}
	token := rand.Text()
	if err = s.DB.Table("sessions").Create(map[string]any{"digest": core.Digest(token), "username": in.Username}).Error; err != nil {
		return err
	}
	_ = s.DB.Exec("update users set last_login=now(), last_activity=now() where username=?", in.Username).Error
	s.RecordEvent(core.AuditInput{
		Username: in.Username, Action: "auth.login", Category: "auth", Severity: "INFO",
		Metadata: map[string]any{"ip": c.IP()},
	})
	return c.JSON(protocol.Session{Token: token, Admin: user.Admin})
}

func (s *Handler) Logout(c fiber.Ctx) error {
	s.RecordEvent(core.AuditInput{Username: core.Current(c).Username, Action: "auth.logout", Category: "auth", Severity: "INFO"})
	return s.DB.Exec("delete from sessions where digest=?", core.Bearer(c)).Error
}

func (s *Handler) Deploy(c fiber.Ctx) error            { return s.deploy(c) }
func (s *Handler) Enroll(c fiber.Ctx) error            { return s.enroll(c) }
func (s *Handler) Heartbeat(c fiber.Ctx) error         { return s.heartbeat(c) }
func (s *Handler) Machine(c fiber.Ctx) error           { return s.machine(c) }
func (s *Handler) Invite(c fiber.Ctx) error            { return s.invite(c) }
func (s *Handler) ChangeOwnPassword(c fiber.Ctx) error { return s.changeOwnPassword(c) }
func (s *Handler) CreateUserRoute(c fiber.Ctx) error   { return s.user(c) }
func (s *Handler) ResetUserPassword(c fiber.Ctx) error { return s.resetUserPassword(c) }
func (s *Handler) CreateGroup(c fiber.Ctx) error       { return s.group(c) }
func (s *Handler) GrantAccess(c fiber.Ctx) error       { return s.access(c) }
