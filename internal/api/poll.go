package api

import (
	"database/sql"
	"errors"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/protocol"
)

// deviceByDigest resolves the bearer token of an agent to its device id.
func (s server) deviceByDigest(c fiber.Ctx) (int64, error) {
	var id int64
	row := s.db.Raw("select id from devices where digest=?", bearer(c)).Row()
	if err := row.Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fiber.ErrUnauthorized
		}
		return 0, err
	}
	return id, nil
}

// poll is the agent's long-poll: it blocks until a command is queued or the
// window closes. It doubles as the liveness signal that marks a device online.
func (s server) poll(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	if err = s.db.Exec("update devices set seen=now() where id=?", id).Error; err != nil {
		return err
	}
	cmd, ok := s.hub.wait(id)
	if !ok {
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.JSON(cmd)
}

// result accepts the agent's reply and hands it to the waiting dispatch.
func (s server) result(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	var r protocol.Result
	if !read(c, &r) {
		return fiber.ErrBadRequest
	}
	s.hub.deliver(id, r)
	return c.SendStatus(fiber.StatusNoContent)
}
