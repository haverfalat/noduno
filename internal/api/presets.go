package api

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/protocol"
)

func (s server) listPresets(c fiber.Ctx) error {
	kind := strings.TrimSpace(c.Query("kind"))
	var items []protocol.UserPreset
	if kind != "" {
		if !validPresetKind(kind) {
			return fiber.ErrBadRequest
		}
		if err := s.db.Raw(`select id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated
			from user_presets where username=? and kind=? order by name`, current(c).Username, kind).Scan(&items).Error; err != nil {
			return err
		}
	} else {
		if err := s.db.Raw(`select id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated
			from user_presets where username=? order by kind, name`, current(c).Username).Scan(&items).Error; err != nil {
			return err
		}
	}
	if items == nil {
		items = []protocol.UserPreset{}
	}
	return c.JSON(items)
}

func (s server) savePreset(c fiber.Ctx) error {
	var in protocol.UserPreset
	if !read(c, &in) || !validPresetKind(in.Kind) {
		return fiber.ErrBadRequest
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 || !json.Valid([]byte(in.Payload)) || len(in.Payload) > 64<<10 {
		return fiber.ErrBadRequest
	}
	if in.Kind == "website" {
		var address string
		if err := json.Unmarshal([]byte(in.Payload), &address); err != nil {
			return fiber.ErrBadRequest
		}
		if _, err := protocol.WebsiteURL(address); err != nil {
			return fiber.ErrBadRequest
		}
	}
	var out protocol.UserPreset
	err := s.db.Raw(`insert into user_presets(username, kind, name, payload, updated)
		values(?, ?, ?, ?::jsonb, now())
		on conflict(username, kind, name) do update set payload=excluded.payload, updated=now()
		returning id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated`,
		current(c).Username, in.Kind, in.Name, in.Payload).Scan(&out).Error
	if err != nil {
		return err
	}
	return c.JSON(out)
}

func (s server) deletePreset(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	res := s.db.Exec("delete from user_presets where id=? and username=?", id, current(c).Username)
	if err := changed(res, fiber.ErrNotFound); err != nil {
		return err
	}
	return c.SendStatus(204)
}

func validPresetKind(kind string) bool {
	return kind == "popup" || kind == "command" || kind == "website"
}
