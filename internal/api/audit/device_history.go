package audit

import (
	"strconv"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/protocol"
)

func (s *Handler) deviceHistory(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var allowed bool
	if core.Current(c).Admin {
		allowed = true
	} else {
		allowed = s.EvaluatePermission(core.Current(c).Username, "devices.view", "device", strconv.FormatInt(id, 10)).Allowed
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	var hist protocol.DeviceHistory
	_ = s.DB.Raw(`select id, device, event, to_char(at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at,
		duration_s, version, ip from connection_events where device=? order by id desc limit 600`, id).Scan(&hist.Connections).Error
	_ = s.DB.Raw(`select to_char(at at time zone 'UTC', 'HH24:MI:SS') as at,
		cpu_pct, mem_pct, disk_pct, net_rx_bps, net_tx_bps, battery_pct, temp_c
		from metrics_history where device=? order by id desc limit 120`, id).Scan(&hist.Metrics).Error
	if hist.Connections == nil {
		hist.Connections = []protocol.ConnectionEvent{}
	}
	if hist.Metrics == nil {
		hist.Metrics = []protocol.MetricPoint{}
	}
	return c.JSON(hist)
}

func (s *Handler) revokeDevice(c fiber.Ctx) error {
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

	revokedDigest := core.Digest("revoked:" + protocol.NewID() + ":" + strconv.FormatInt(id, 10))
	res := s.DB.Exec("update devices set digest=?, revoked_at=now() where id=?", revokedDigest, id)
	if err := core.Changed(res, fiber.ErrNotFound); err != nil {
		return err
	}
	s.Presence.Replace(id, nil)
	s.CloseDeviceSessions(id)
	_ = s.DB.Exec("insert into connection_events(device,event,ip) values(?,?,?)", id, "decommissioned", c.IP()).Error
	s.RecordAudit(core.Current(c).Username, id, "device.revoke", "", "ok", "")
	s.Changes.Notify()
	return c.SendStatus(204)
}

func (s *Handler) agentDecommission(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	revokedDigest := core.Digest("decommissioned:" + protocol.NewID() + ":" + strconv.FormatInt(id, 10))
	res := s.DB.Exec("update devices set digest=?, revoked_at=now() where id=? and digest=?", revokedDigest, id, core.Bearer(c))
	if err := core.Changed(res, fiber.ErrUnauthorized); err != nil {
		s.RecordAudit("agent", id, "agent.uninstall.decommission", "", "failed", "credential revocation failed")
		return err
	}
	s.Presence.Replace(id, nil)
	s.CloseDeviceSessions(id)
	_ = s.DB.Exec("insert into connection_events(device,event,ip) values(?,?,?)", id, "decommissioned", c.IP()).Error
	s.RecordAudit("agent", id, "agent.uninstall.decommission", "", "ok", "")
	s.Changes.Notify()
	return c.SendStatus(204)
}

func (s *Handler) RegisterAgentRoutes(app fiber.Router) {
	app.Post("/agent/events", s.agentEvents)
	app.Post("/agent/decommission", s.NotifyAfter(s.agentDecommission))
}

func (s *Handler) RegisterAdminRoutes(app fiber.Router) {
	app.Post("/audit/ui", s.uiAuditEvent)
	app.Post("/devices/:id/revoke", s.NotifyAfter(s.revokeDevice))
	app.Get("/devices/:id/history", s.deviceHistory)
	app.Get("/audit", s.listAudit)
}
