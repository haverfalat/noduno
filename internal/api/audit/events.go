package audit

import (
	"strings"

	"noduno/internal/api/core"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"

	"github.com/gofiber/fiber/v3"
)

type Handler struct{ *core.Env }

func (s *Handler) uiAuditEvent(c fiber.Ctx) error {
	var in struct {
		DeviceID int64          `json:"device_id"`
		Action   string         `json:"action"`
		Detail   string         `json:"detail"`
		Metadata map[string]any `json:"metadata"`
	}
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Action) == "" {
		return fiber.ErrBadRequest
	}
	act := strings.TrimSpace(in.Action)
	if !strings.HasPrefix(act, "ui.") {
		act = "ui." + act
	}
	if in.Detail != "" {
		act += " " + in.Detail
	}
	if len(act) > 512 {
		act = act[:512]
	}
	meta := in.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	meta["ip"] = c.IP()
	s.RecordEvent(core.AuditInput{
		Username: core.Current(c).Username,
		Device:   in.DeviceID,
		Action:   act,
		Category: events.InferCategory(act),
		Severity: events.SevInfo,
		Metadata: meta,
	})
	return c.SendStatus(204)
}

func (s *Handler) agentEvents(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var batch []protocol.AgentEvent
	if !core.ReadJSON(c, &batch) || len(batch) == 0 || len(batch) > 200 {
		return fiber.ErrBadRequest
	}
	for _, ev := range batch {
		act := strings.TrimSpace(ev.Action)
		if act == "" || len(act) > 256 {
			continue
		}
		if ev.Detail != "" {
			act = act + ": " + ev.Detail
			if len(act) > 512 {
				r := []rune(act)
				if len(r) > 512 {
					act = string(r[:512])
				}
			}
		}
		cat := ev.Category
		if cat == "" {
			cat = events.InferCategory(ev.Action)
		}
		sev := ev.Severity
		if sev == "" {
			sev = events.SevInfo
		}
		s.RecordEvent(core.AuditInput{
			Username: "device-agent",
			Device:   id,
			Action:   act,
			Category: cat,
			Severity: sev,
			Result:   "ok",
			Metadata: ev.Metadata,
		})
	}
	return c.SendStatus(204)
}
