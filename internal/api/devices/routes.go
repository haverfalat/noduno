package devices

import (
	"github.com/gofiber/fiber/v3"
	"noduno/internal/api/core"
)

type Handler struct{ *core.Env }

func (s *Handler) Report(c fiber.Ctx) error       { return s.report(c) }
func (s *Handler) Inventory(c fiber.Ctx) error    { return s.inventory(c) }
func (s *Handler) Remove(c fiber.Ctx) error       { return s.remove(c) }
func (s *Handler) AudioSetting(c fiber.Ctx) error { return s.audioSetting(c) }
func (s *Handler) ListPresets(c fiber.Ctx) error  { return s.listPresets(c) }
func (s *Handler) SavePreset(c fiber.Ctx) error   { return s.savePreset(c) }
func (s *Handler) DeletePreset(c fiber.Ctx) error { return s.deletePreset(c) }
