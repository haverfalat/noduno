package devices

import (
	"database/sql"
	"errors"
	"noduno/internal/api/core"

	"github.com/gofiber/fiber/v3"

	"noduno/pkg/protocol"
)

func (s *Handler) deviceByDigest(c fiber.Ctx) (int64, error) {
	var id int64
	row := s.DB.Raw("select id from devices where digest=?", core.Bearer(c)).Row()
	if err := row.Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fiber.ErrUnauthorized
		}
		return 0, err
	}
	return id, nil
}

func (s *Handler) poll(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	if err = s.DB.Exec("update devices set seen=now() where id=?", id).Error; err != nil {
		return err
	}
	cmd, ok := s.Hub.Wait(id)
	if !ok {
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.JSON(cmd)
}

func (s *Handler) result(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var r protocol.Result
	if !core.ReadJSON(c, &r) {
		return fiber.ErrBadRequest
	}
	s.Hub.Deliver(id, r)
	return c.SendStatus(fiber.StatusNoContent)
}
