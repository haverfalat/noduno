package audit

import (
	"strconv"
	"strings"
	"time"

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
	limit := 500
	if q := strings.TrimSpace(c.Query("limit")); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= 3000 {
			limit = n
		}
	}

	mWhere := []string{"device=?"}
	mArgs := []any{id}
	fromRaw := strings.TrimSpace(c.Query("from"))
	toRaw := strings.TrimSpace(c.Query("to"))
	rangeRaw := strings.ToLower(strings.TrimSpace(c.Query("range")))
	if fromRaw != "" {
		if ts, ok := parseAuditTime(fromRaw, false); ok {
			mWhere = append(mWhere, "at >= ?")
			mArgs = append(mArgs, ts)
		}
	} else if rangeRaw != "" && rangeRaw != "all" {
		var dur time.Duration
		switch rangeRaw {
		case "15m":
			dur = 15 * time.Minute
		case "1h":
			dur = time.Hour
		case "6h":
			dur = 6 * time.Hour
		case "24h":
			dur = 24 * time.Hour
		case "7d":
			dur = 7 * 24 * time.Hour
		case "30d":
			dur = 30 * 24 * time.Hour
		}
		if dur > 0 {
			mWhere = append(mWhere, "at >= ?")
			mArgs = append(mArgs, time.Now().UTC().Add(-dur))
		}
	}
	if toRaw != "" {
		if ts, ok := parseAuditTime(toRaw, true); ok {
			mWhere = append(mWhere, "at <= ?")
			mArgs = append(mArgs, ts)
		}
	}
	mArgs = append(mArgs, limit)

	var hist protocol.DeviceHistory
	_ = s.DB.Raw(`select id, device, event, to_char(at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at,
		duration_s, version, ip from connection_events where `+strings.Join(mWhere, " and ")+` order by id desc limit 600`, append(append([]any{}, mArgs[:len(mArgs)-1]...))...).Scan(&hist.Connections).Error
	_ = s.DB.Raw(`select to_char(at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at,
		cpu_pct, mem_pct, disk_pct, net_rx_bps, net_tx_bps, battery_pct, temp_c
		from metrics_history where `+strings.Join(mWhere, " and ")+` order by id desc limit ?`, mArgs...).Scan(&hist.Metrics).Error
	if hist.Connections == nil {
		hist.Connections = []protocol.ConnectionEvent{}
	}
	if hist.Metrics == nil {
		hist.Metrics = []protocol.MetricPoint{}
	}
	hist.Summary = summarizeDeviceHistory(hist.Metrics, hist.Connections)
	return c.JSON(hist)
}

func summarizeDeviceHistory(metrics []protocol.MetricPoint, conns []protocol.ConnectionEvent) protocol.DeviceHistorySummary {
	var sum protocol.DeviceHistorySummary
	sum.SampleCount = len(metrics)
	sum.BattMin = -1
	sum.BattMax = -1
	if len(metrics) > 0 {
		sum.CPUMin = metrics[0].CPUPct
		sum.CPUMax = metrics[0].CPUPct
		sum.MemMin = metrics[0].MemPct
		sum.MemMax = metrics[0].MemPct
		sum.DiskMax = metrics[0].DiskPct
		var cpuTot, memTot, diskTot, rxTot, txTot, tempTot float64
		var tempCount int
		for _, m := range metrics {
			cpuTot += m.CPUPct
			memTot += m.MemPct
			diskTot += m.DiskPct
			rxTot += float64(m.NetRxBps)
			txTot += float64(m.NetTxBps)
			if m.CPUPct < sum.CPUMin {
				sum.CPUMin = m.CPUPct
			}
			if m.CPUPct > sum.CPUMax {
				sum.CPUMax = m.CPUPct
			}
			if m.MemPct < sum.MemMin {
				sum.MemMin = m.MemPct
			}
			if m.MemPct > sum.MemMax {
				sum.MemMax = m.MemPct
			}
			if m.DiskPct > sum.DiskMax {
				sum.DiskMax = m.DiskPct
			}
			if m.NetRxBps > sum.NetRxPeak {
				sum.NetRxPeak = m.NetRxBps
			}
			if m.NetTxBps > sum.NetTxPeak {
				sum.NetTxPeak = m.NetTxBps
			}
			if m.TempC > 0 {
				tempTot += m.TempC
				tempCount++
				if m.TempC > sum.TempMax {
					sum.TempMax = m.TempC
				}
			}
			if m.BatteryPct >= 0 {
				if sum.BattMin < 0 || m.BatteryPct < sum.BattMin {
					sum.BattMin = m.BatteryPct
				}
				if sum.BattMax < 0 || m.BatteryPct > sum.BattMax {
					sum.BattMax = m.BatteryPct
				}
			}
		}
		n := float64(len(metrics))
		sum.CPUAvg = cpuTot / n
		sum.MemAvg = memTot / n
		sum.DiskAvg = diskTot / n
		sum.NetRxAvg = rxTot / n
		sum.NetTxAvg = txTot / n
		if tempCount > 0 {
			sum.TempAvg = tempTot / float64(tempCount)
		}
	}
	for _, ce := range conns {
		if ce.Event == "connected" {
			sum.ConnectCount++
			if ce.DurationS > 0 {
				sum.TotalOfflineS += ce.DurationS
				if ce.DurationS > sum.LongestOfflineS {
					sum.LongestOfflineS = ce.DurationS
				}
			}
		} else if ce.Event == "disconnected" {
			sum.DisconnectCount++
			if ce.DurationS > 0 {
				sum.TotalOnlineS += ce.DurationS
				if ce.DurationS > sum.LongestOnlineS {
					sum.LongestOnlineS = ce.DurationS
				}
			}
		}
	}
	return sum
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
