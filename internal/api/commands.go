package api

import (
	"errors"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"

	"noduno/internal/protocol"
)

// canOperate reports whether the caller may drive this device: server admins
// may touch anything, everyone else needs an operational grant (via device
// group operator membership, IAM role, account group role, policy, or direct
// override) on this device, its device group, or globally.
func (s server) canOperate(c fiber.Ctx, device int64) (bool, error) {
	var d struct{ Team string }
	err := s.db.Table("devices").Select("team").Take(&d, "id=?", device).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, fiber.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if current(c).Admin {
		return true, nil
	}
	return s.canOperateScope(current(c).Username, "device", strconv.FormatInt(device, 10)), nil
}

func (s server) canManageGroup(c fiber.Ctx, team string) (bool, error) {
	if current(c).Admin {
		return true, nil
	}
	return s.canOperateScope(current(c).Username, "device_group", team), nil
}

// command relays one envelope to a live agent and waits for its reply.
func (s server) command(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if !s.hub.online(id) {
		return fiber.NewError(fiber.StatusConflict, "device offline")
	}
	var cmd protocol.Command
	if !read(c, &cmd) || cmd.Kind == "" {
		return fiber.ErrBadRequest
	}
	if cmd.ID == "" {
		cmd.ID = protocol.NewID()
	}
	result, err := s.hub.dispatch(id, cmd, 100*time.Second)
	if err != nil {
		return fiber.NewError(fiber.StatusGatewayTimeout, err.Error())
	}
	return c.JSON(result)
}
