package devices

import (
	"noduno/internal/api/core"
	"noduno/pkg/core/events"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"

	"noduno/pkg/protocol"
)

func (s *Handler) groups(c fiber.Ctx, manage bool) *gorm.DB {
	u := core.Current(c)
	q := s.DB.Table("groups").Joins("left join memberships on team=name and username=?", u.Username)
	if u.Admin {
		return q
	}
	if manage {
		return q.Where("role='operator'")
	}
	return q.Where("role is not null")
}

func (s *Handler) inventory(c fiber.Ctx) error {
	var inv protocol.Inventory
	u := core.Current(c)
	if u.Admin {
		if err := s.groups(c, false).Select("name, true as manage").Order("name").Scan(&inv.Groups).Error; err != nil {
			return err
		}
		if err := s.DB.Table("devices").Select(`devices.report,devices.host,devices.os,devices.arch,devices.cpus as "CPUs",devices.uid,devices.username,devices.memory,devices.version,
 coalesce(devices.profile_id,0) as profile_id, devices.profile_version, devices.install_id,
 coalesce(p.name,'') as profile_name,
 (coalesce(devices.profile_id,0)=0 or (devices.profile_version>=coalesce(p.version,0) and p.deleted_at is null)) as config_up_to_date,
 devices.id,devices.team as "Group",devices.lastip as "IP", coalesce(devices.notes,'') as notes,
 to_char(devices.seen at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as last_seen`).
			Joins("left join agent_profiles p on p.id=devices.profile_id").
			Order("devices.team,devices.host,devices.id").Scan(&inv.Devices).Error; err != nil {
			return err
		}
		for i := range inv.Devices {
			inv.Devices[i].Manage = true
		}
	} else {
		var allDevs []protocol.Device
		if err := s.DB.Table("devices").Select(`devices.report,devices.host,devices.os,devices.arch,devices.cpus as "CPUs",devices.uid,devices.username,devices.memory,devices.version,
 coalesce(devices.profile_id,0) as profile_id, devices.profile_version, devices.install_id,
 coalesce(p.name,'') as profile_name,
 (coalesce(devices.profile_id,0)=0 or (devices.profile_version>=coalesce(p.version,0) and p.deleted_at is null)) as config_up_to_date,
 devices.id,devices.team as "Group",devices.lastip as "IP", coalesce(devices.notes,'') as notes,
 to_char(devices.seen at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as last_seen`).
			Joins("left join agent_profiles p on p.id=devices.profile_id").
			Order("devices.team,devices.host,devices.id").Scan(&allDevs).Error; err != nil {
			return err
		}
		visibleTeams := map[string]bool{}
		for _, d := range allDevs {
			devStr := strconv.FormatInt(d.ID, 10)
			if s.EvaluatePermission(u.Username, "devices.view", "device", devStr).Allowed {
				d.Manage = s.CanOperateScope(u.Username, "device", devStr)
				inv.Devices = append(inv.Devices, d)
				visibleTeams[d.Group] = true
			}
		}
		var allGroups []protocol.Group
		if err := s.DB.Table("groups").Select("name").Order("name").Scan(&allGroups).Error; err != nil {
			return err
		}
		for _, g := range allGroups {
			canViewGroup := visibleTeams[g.Name] || s.EvaluatePermission(u.Username, "devices.view", "device_group", g.Name).Allowed
			if canViewGroup {
				g.Manage = s.CanOperateScope(u.Username, "device_group", g.Name)
				inv.Groups = append(inv.Groups, g)
			}
		}
	}
	for i := range inv.Devices {
		inv.Devices[i].Online = s.Presence.Online(inv.Devices[i].ID)
	}
	if u.Admin {
		if err := s.DB.Table("users").Select("username, admin").Order("username").Scan(&inv.Accounts).Error; err != nil {
			return err
		}
		if err := s.DB.Table("memberships").Select(`username, team as "Group", role`).Order("username, team").Scan(&inv.Grants).Error; err != nil {
			return err
		}
	}
	return c.JSON(inv)
}

func (s *Handler) remove(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	result := s.DB.Exec("delete from devices where id=?", id)
	if err := core.Changed(result, fiber.ErrNotFound); err != nil {
		return err
	}
	s.Presence.Replace(id, nil)
	s.Changes.Notify()
	return nil
}

func (s *Handler) UpdateNotes(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	var body struct {
		Notes string `json:"notes"`
	}
	if !core.ReadJSON(c, &body) {
		return fiber.ErrBadRequest
	}
	notes := strings.TrimSpace(body.Notes)
	if len(notes) > 16384 {
		notes = notes[:16384]
	}
	res := s.DB.Exec("update devices set notes=? where id=?", notes, id)
	if err := core.Changed(res, fiber.ErrNotFound); err != nil {
		return err
	}
	s.RecordEvent(core.AuditInput{
		Username: u.Username,
		Device:   id,
		Action:   "device.notes.update",
		Result:   "ok",
		Category: events.CatAgent,
		Severity: events.SevInfo,
		Metadata: map[string]any{"length": len(notes)},
	})
	s.Changes.Notify()
	return c.JSON(map[string]string{"notes": notes})
}
