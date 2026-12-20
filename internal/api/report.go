package api

import (
	"encoding/json"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
	"noduno/internal/protocol"
)

// A report doubles as the heartbeat for agents with detailed inventory.
func (s server) report(c fiber.Ctx) error {
	var report protocol.Report
	if len(c.BodyRaw()) > 512<<10 || !read(c, &report) {
		return fiber.ErrBadRequest
	}
	payload, err := json.Marshal(report)
	if err != nil {
		return err
	}
	var changes []protocol.AudioSetting
	var updated struct {
		ID      int64
		Changed bool
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Raw(`with previous as (
 select id, report from devices where digest=? for update
 ) update devices d set report=?::jsonb,seen=now() from previous p where d.id=p.id
 returning d.id,p.report is distinct from d.report as changed`, bearer(c), string(payload)).Scan(&updated)
		if err := changed(result, fiber.ErrUnauthorized); err != nil {
			return err
		}
		var pending []struct{ Setting string }
		err := tx.Raw(`with pending as (
   delete from audio_settings where device=? returning *
  ) select p.setting::text as setting from pending p
  join devices d on d.id=p.device join users u on u.username=p.issuer
  left join memberships m on m.username=p.issuer and m.team=d.team
  where p.expires>now() and (u.admin or m.role='operator') order by p.expires`, updated.ID).Scan(&pending).Error
		if err != nil {
			return err
		}
		for _, row := range pending {
			var setting protocol.AudioSetting
			if err := json.Unmarshal([]byte(row.Setting), &setting); err != nil {
				return err
			}
			if setting.ValidFor(report.Audio) {
				changes = append(changes, setting)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if report.Metrics != nil {
		m := report.Metrics
		// Store at most one historical sample per 25s per device to keep storage lightweight.
		_ = s.db.Exec(`insert into metrics_history(device,cpu_pct,mem_pct,disk_pct,net_rx_bps,net_tx_bps,battery_pct,temp_c)
			select ?,?,?,?,?,?,?,?
			where not exists(select 1 from metrics_history where device=? and at > now() - interval '25 seconds')`,
			updated.ID, m.CPUPct, m.MemPct, m.DiskPct, m.NetRxBps, m.NetTxBps, m.BatteryPct, m.TempC, updated.ID).Error
	}
	if updated.Changed {
		s.changes.notify()
	}
	return c.JSON(changes)
}

func (s server) audioSetting(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	var setting protocol.AudioSetting
	if err != nil || !read(c, &setting) || len(setting.Output) > 512 {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	if !s.presence.online(id) {
		return fiber.NewError(409, "Device offline")
	}
	var raw string
	result := s.db.Raw(`select report::text from devices where id=? and report is not null and seen>now()-interval '10 seconds'`, id).Scan(&raw)
	if err := changed(result, fiber.NewError(409, "Audio control unavailable")); err != nil {
		return err
	}
	var report protocol.Report
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return err
	}
	if !setting.ValidFor(report.Audio) {
		return fiber.NewError(409, "Check the output and audio permissions")
	}
	data, err := json.Marshal(setting)
	if err != nil {
		return err
	}
	key := setting.Output
	if setting.Default {
		if setting.Volume != nil {
			return fiber.ErrBadRequest
		}
		key = ""
	}
	err = s.db.Exec(`insert into audio_settings(device,output,setting,issuer,expires)
 values(?,?,?::jsonb,?,clock_timestamp()+interval '10 seconds')
 on conflict(device,output) do update set setting=excluded.setting,issuer=excluded.issuer,expires=excluded.expires`,
		id, key, string(data), current(c).Username).Error
	if err == nil {
		s.changes.wakeAudio(id)
	}
	return err
}
