package devices

import (
	"encoding/json"
	"noduno/internal/api/core"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/protocol"
)

func (s *Handler) listPresets(c fiber.Ctx) error {
	kind := strings.TrimSpace(c.Query("kind"))
	var items []protocol.UserPreset
	if kind != "" {
		if !validPresetKind(kind) {
			return fiber.ErrBadRequest
		}
		if err := s.DB.Raw(`select id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated
			from user_presets where username=? and kind=? order by name`, core.Current(c).Username, kind).Scan(&items).Error; err != nil {
			return err
		}
	} else {
		if err := s.DB.Raw(`select id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated
			from user_presets where username=? order by kind, name`, core.Current(c).Username).Scan(&items).Error; err != nil {
			return err
		}
	}
	if items == nil {
		items = []protocol.UserPreset{}
	}
	return c.JSON(items)
}

func (s *Handler) savePreset(c fiber.Ctx) error {
	var in protocol.UserPreset
	if !core.ReadJSON(c, &in) || !validPresetKind(in.Kind) {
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
	err := s.DB.Raw(`insert into user_presets(username, kind, name, payload, updated)
		values(?, ?, ?, ?::jsonb, now())
		on conflict(username, kind, name) do update set payload=excluded.payload, updated=now()
		returning id, kind, name, payload::text as payload, to_char(updated at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as updated`,
		core.Current(c).Username, in.Kind, in.Name, in.Payload).Scan(&out).Error
	if err != nil {
		return err
	}
	return c.JSON(out)
}

func (s *Handler) deletePreset(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	res := s.DB.Exec("delete from user_presets where id=? and username=?", id, core.Current(c).Username)
	if err := core.Changed(res, fiber.ErrNotFound); err != nil {
		return err
	}
	return c.SendStatus(204)
}

func validPresetKind(kind string) bool {
	return kind == "popup" || kind == "command" || kind == "website"
}
