package api

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"

	"noduno/internal/protocol"
)

func (s server) groups(c fiber.Ctx, manage bool) *gorm.DB {
	u := current(c)
	q := s.db.Table("groups").Joins("left join memberships on team=name and username=?", u.Username)
	if u.Admin {
		return q
	}
	if manage {
		return q.Where("role='operator'")
	}
	return q.Where("role is not null")
}

func (s server) inventory(c fiber.Ctx) error {
	var inv protocol.Inventory
	u := current(c)
	if u.Admin {
		if err := s.groups(c, false).Select("name, true as manage").Order("name").Scan(&inv.Groups).Error; err != nil {
			return err
		}
		if err := s.db.Table("devices").Select(`report,host,os,arch,cpus as "CPUs",uid,username,memory,version,
 id,team as "Group",lastip as "IP",
 to_char(seen at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as last_seen`).
			Order("team,host,id").Scan(&inv.Devices).Error; err != nil {
			return err
		}
		for i := range inv.Devices {
			inv.Devices[i].Manage = true
		}
	} else {
		var allDevs []protocol.Device
		if err := s.db.Table("devices").Select(`report,host,os,arch,cpus as "CPUs",uid,username,memory,version,
 id,team as "Group",lastip as "IP",
 to_char(seen at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as last_seen`).
			Order("team,host,id").Scan(&allDevs).Error; err != nil {
			return err
		}
		visibleTeams := map[string]bool{}
		for _, d := range allDevs {
			devStr := strconv.FormatInt(d.ID, 10)
			if s.evaluatePermission(u.Username, "devices.view", "device", devStr).Allowed {
				d.Manage = s.canOperateScope(u.Username, "device", devStr)
				inv.Devices = append(inv.Devices, d)
				visibleTeams[d.Group] = true
			}
		}
		var allGroups []protocol.Group
		if err := s.db.Table("groups").Select("name").Order("name").Scan(&allGroups).Error; err != nil {
			return err
		}
		for _, g := range allGroups {
			canViewGroup := visibleTeams[g.Name] || s.evaluatePermission(u.Username, "devices.view", "device_group", g.Name).Allowed
			if canViewGroup {
				g.Manage = s.canOperateScope(u.Username, "device_group", g.Name)
				inv.Groups = append(inv.Groups, g)
			}
		}
	}
	for i := range inv.Devices {
		inv.Devices[i].Online = s.presence.online(inv.Devices[i].ID)
	}
	if u.Admin {
		if err := s.db.Table("users").Select("username, admin").Order("username").Scan(&inv.Accounts).Error; err != nil {
			return err
		}
		if err := s.db.Table("memberships").Select(`username, team as "Group", role`).Order("username, team").Scan(&inv.Grants).Error; err != nil {
			return err
		}
	}
	return c.JSON(inv)
}

func (s server) remove(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := current(c)
	if !u.Admin && !s.evaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	result := s.db.Exec("delete from devices where id=?", id)
	if err := changed(result, fiber.ErrNotFound); err != nil {
		return err
	}
	s.presence.replace(id, nil)
	return nil
}
