package auth

import (
	"noduno/internal/api/core"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"noduno/pkg/protocol"
)

var name = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,48}$`)

func CreateUser(db *gorm.DB, in protocol.Login, admin bool) error {
	if !name.MatchString(in.Username) || len(in.Password) < 12 || len(in.Password) > 72 {
		return fiber.ErrBadRequest
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if err != nil {
		return err
	}
	return db.Create(&core.User{Username: in.Username, Password: hash, Admin: admin}).Error
}

func (s *Handler) user(c fiber.Ctx) error {
	var in protocol.Login
	if !core.ReadJSON(c, &in) {
		return fiber.ErrBadRequest
	}
	return CreateUser(s.DB, in, false)
}

func (s *Handler) changeOwnPassword(c fiber.Ctx) error {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !core.ReadJSON(c, &body) {
		return fiber.ErrBadRequest
	}
	if len(body.NewPassword) < 12 || len(body.NewPassword) > 72 {
		return fiber.NewError(fiber.StatusBadRequest, "password must be 12 to 72 bytes")
	}
	me := core.Current(c)
	var u core.User
	if err := s.DB.Where("username = ?", me.Username).Take(&u).Error; err != nil {
		return fiber.ErrNotFound
	}
	if bcrypt.CompareHashAndPassword(u.Password, []byte(body.CurrentPassword)) != nil {
		s.RecordEvent(core.AuditInput{Username: me.Username, Action: "user.password.change", Result: "denied", ErrText: "invalid current password", Category: "auth", Severity: "WARN"})
		return fiber.ErrUnauthorized
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := s.DB.Model(&core.User{}).Where("username = ?", me.Username).Update("password", hash).Error; err != nil {
		return err
	}
	s.RecordEvent(core.AuditInput{Username: me.Username, Action: "user.password.change", Result: "ok", Category: "auth", Severity: "INFO"})
	return c.JSON(map[string]any{"ok": true})
}

func (s *Handler) resetUserPassword(c fiber.Ctx) error {
	target := strings.TrimSpace(c.Params("username"))
	if !name.MatchString(target) {
		return fiber.ErrBadRequest
	}
	var body struct {
		NewPassword string `json:"new_password"`
	}
	if !core.ReadJSON(c, &body) {
		return fiber.ErrBadRequest
	}
	if len(body.NewPassword) < 12 || len(body.NewPassword) > 72 {
		return fiber.NewError(fiber.StatusBadRequest, "password must be 12 to 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	res := s.DB.Model(&core.User{}).Where("username = ?", target).Update("password", hash)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fiber.ErrNotFound
	}
	s.RecordEvent(core.AuditInput{Username: core.Current(c).Username, Action: "user.password.reset", Result: "ok", Category: "iam", Severity: "WARN", Metadata: map[string]any{"target_user": target}})
	return c.JSON(map[string]any{"ok": true})
}

func (s *Handler) group(c fiber.Ctx) error {
	var group string
	if !core.ReadJSON(c, &group) || !name.MatchString(group) {
		return fiber.ErrBadRequest
	}
	raw := protocol.NewID()
	return s.DB.Table("groups").Create(map[string]any{
		"name":   group,
		"token":  core.Digest(raw),
		"secret": raw,
	}).Error
}

func (s *Handler) access(c fiber.Ctx) error {
	var g protocol.Grant
	if !core.ReadJSON(c, &g) || !name.MatchString(g.Username) || !name.MatchString(g.Group) {
		return fiber.ErrBadRequest
	}
	m := core.Membership{Username: g.Username, Team: g.Group, Role: g.Role}
	switch g.Role {
	case "none":
		return s.DB.Delete(&m).Error
	case "viewer", "operator":
		return s.DB.Save(&m).Error
	}
	return fiber.ErrBadRequest
}
