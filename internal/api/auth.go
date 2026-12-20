package api

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"noduno/internal/protocol"
)

func digest(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func bearer(c fiber.Ctx) []byte {
	if webDigest := fiber.Locals[[]byte](c, webSessionDigest); webDigest != nil {
		return webDigest
	}
	token, ok := strings.CutPrefix(c.Get("Authorization"), "Bearer ")
	if !ok {
		return nil
	}
	return digest(token)
}

func (s server) login(c fiber.Ctx) error {
	var in protocol.Login
	if !read(c, &in) {
		return fiber.ErrBadRequest
	}
	var user User
	var status string
	var expired bool
	err := s.db.Raw(`select username, password, admin, coalesce(status,'active') as status,
		(expires_at is not null and expires_at <= now()) as expired
		from users where username = ?`, in.Username).Row().Scan(&user.Username, &user.Password, &user.Admin, &status, &expired)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		// sql.ErrNoRows comes from Row().Scan
		return fiber.ErrUnauthorized
	}
	if status != "active" || expired || len(in.Password) > 72 || bcrypt.CompareHashAndPassword(user.Password, []byte(in.Password)) != nil {
		s.recordEvent(auditInput{
			Username: in.Username, Action: "auth.login.failed", Result: "denied",
			Category: "auth", Severity: "WARN", Metadata: map[string]any{"ip": c.IP(), "status": status},
		})
		return fiber.ErrUnauthorized
	}
	token := rand.Text()
	if err = s.db.Table("sessions").Create(map[string]any{"digest": digest(token), "username": in.Username}).Error; err != nil {
		return err
	}
	_ = s.db.Exec("update users set last_login=now(), last_activity=now() where username=?", in.Username).Error
	s.recordEvent(auditInput{
		Username: in.Username, Action: "auth.login", Category: "auth", Severity: "INFO",
		Metadata: map[string]any{"ip": c.IP()},
	})
	return c.JSON(protocol.Session{Token: token, Admin: user.Admin})
}

func current(c fiber.Ctx) User { return fiber.Locals[User](c, "user") }

func (s server) authenticate(c fiber.Ctx) error {
	var user User
	err := s.db.Select("users.username,admin").Joins("join sessions using(username)").
		Take(&user, "digest=? and expires>now() and coalesce(users.status,'active')='active' and (users.expires_at is null or users.expires_at>now())", bearer(c)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fiber.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	c.Locals("user", user)
	return c.Next()
}

func (s server) logout(c fiber.Ctx) error {
	s.recordEvent(auditInput{Username: current(c).Username, Action: "auth.logout", Category: "auth", Severity: "INFO"})
	return s.db.Exec("delete from sessions where digest=?", bearer(c)).Error
}
