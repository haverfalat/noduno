package api

import (
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"noduno/internal/protocol"
)

type User struct {
	Username string `gorm:"primaryKey"`
	Password []byte
	Admin    bool
}

type Membership struct {
	Username string `gorm:"primaryKey"`
	Team     string `gorm:"primaryKey"`
	Role     string
}

var name = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,48}$`)

func CreateUser(db *gorm.DB, in protocol.Login, admin bool) error {
	if !name.MatchString(in.Username) || len(in.Password) < 12 || len(in.Password) > 72 {
		return fiber.ErrBadRequest
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if err != nil {
		return err
	}
	return db.Create(&User{in.Username, hash, admin}).Error
}

func (s server) user(c fiber.Ctx) error {
	var in protocol.Login
	if !read(c, &in) {
		return fiber.ErrBadRequest
	}
	return CreateUser(s.db, in, false)
}

func (s server) changeOwnPassword(c fiber.Ctx) error {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !read(c, &body) {
		return fiber.ErrBadRequest
	}
	if len(body.NewPassword) < 12 || len(body.NewPassword) > 72 {
		return fiber.NewError(fiber.StatusBadRequest, "password must be 12 to 72 bytes")
	}
	me := current(c)
	var u User
	if err := s.db.Where("username = ?", me.Username).Take(&u).Error; err != nil {
		return fiber.ErrNotFound
	}
	if bcrypt.CompareHashAndPassword(u.Password, []byte(body.CurrentPassword)) != nil {
		s.recordEvent(auditInput{Username: me.Username, Action: "user.password.change", Result: "denied", ErrText: "invalid current password", Category: "auth", Severity: "WARN"})
		return fiber.ErrUnauthorized
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := s.db.Model(&User{}).Where("username = ?", me.Username).Update("password", hash).Error; err != nil {
		return err
	}
	s.recordEvent(auditInput{Username: me.Username, Action: "user.password.change", Result: "ok", Category: "auth", Severity: "INFO"})
	return c.JSON(map[string]any{"ok": true})
}

func (s server) resetUserPassword(c fiber.Ctx) error {
	target := strings.TrimSpace(c.Params("username"))
	if !name.MatchString(target) {
		return fiber.ErrBadRequest
	}
	var body struct {
		NewPassword string `json:"new_password"`
	}
	if !read(c, &body) {
		return fiber.ErrBadRequest
	}
	if len(body.NewPassword) < 12 || len(body.NewPassword) > 72 {
		return fiber.NewError(fiber.StatusBadRequest, "password must be 12 to 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	res := s.db.Model(&User{}).Where("username = ?", target).Update("password", hash)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fiber.ErrNotFound
	}
	s.recordEvent(auditInput{Username: current(c).Username, Action: "user.password.reset", Result: "ok", Category: "iam", Severity: "WARN", Metadata: map[string]any{"target_user": target}})
	return c.JSON(map[string]any{"ok": true})
}

func (s server) group(c fiber.Ctx) error {
	var group string
	if !read(c, &group) || !name.MatchString(group) {
		return fiber.ErrBadRequest
	}
	raw := protocol.NewID()
	return s.db.Table("groups").Create(map[string]any{
		"name":   group,
		"token":  digest(raw),
		"secret": raw,
	}).Error
}

func (s server) access(c fiber.Ctx) error {
	var g protocol.Grant
	if !read(c, &g) || !name.MatchString(g.Username) || !name.MatchString(g.Group) {
		return fiber.ErrBadRequest
	}
	m := Membership{g.Username, g.Group, g.Role}
	switch g.Role {
	case "none":
		return s.db.Delete(&m).Error
	case "viewer", "operator":
		return s.db.Save(&m).Error
	}
	return fiber.ErrBadRequest
}
