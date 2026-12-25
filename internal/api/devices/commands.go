package devices

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/protocol"
)

func (s *Handler) command(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.CanOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if !s.Hub.Online(id) {
		return fiber.NewError(fiber.StatusConflict, "device offline")
	}
	var cmd protocol.Command
	if !core.ReadJSON(c, &cmd) || cmd.Kind == "" {
		return fiber.ErrBadRequest
	}
	if cmd.ID == "" {
		cmd.ID = protocol.NewID()
	}
	result, err := s.Hub.Dispatch(id, cmd, 100*time.Second)
	if err != nil {
		return fiber.NewError(fiber.StatusGatewayTimeout, err.Error())
	}
	return c.JSON(result)
}
