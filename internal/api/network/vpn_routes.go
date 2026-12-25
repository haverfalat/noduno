package network

import (
	"encoding/json"
	"noduno/internal/api/core"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

func (s *Handler) listVPNRouteRules(c fiber.Ctx) error {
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
	rows, err := s.DB.Raw(
		`select id, device_id, name, cidr, active, activated_for_admin, activated_by_groups::text, activated_by_devices::text, created_by, to_char(updated_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS')
		 from vpn_route_rules where device_id=? order by id asc`, id).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []protocol.VPNRouteRule{}
	for rows.Next() {
		var r protocol.VPNRouteRule
		var grpJSON, actJSON string
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.Name, &r.CIDR, &r.Active, &r.ActivatedForAdmin, &grpJSON, &actJSON, &r.CreatedBy, &r.UpdatedAt); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(grpJSON), &r.ActivatedByGroups)
		if r.ActivatedByGroups == nil {
			r.ActivatedByGroups = []string{}
		}
		_ = json.Unmarshal([]byte(actJSON), &r.ActivatedByDevices)
		if r.ActivatedByDevices == nil {
			r.ActivatedByDevices = []int64{}
		}
		out = append(out, r)
	}
	return c.JSON(out)
}

func (s *Handler) saveVPNRouteRule(c fiber.Ctx) error {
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
	var in protocol.VPNRouteRule
	if !core.ReadJSON(c, &in) {
		return fiber.ErrBadRequest
	}
	cidr, err := protocol.ValidateCIDR(strings.TrimSpace(in.CIDR))
	if err != nil {
		return fiber.NewError(400, err.Error())
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = cidr
	}
	var cleanGroups []string
	for _, g := range in.ActivatedByGroups {
		g = strings.TrimSpace(g)
		if g != "" {
			cleanGroups = append(cleanGroups, g)
		}
	}
	slices.Sort(cleanGroups)
	cleanGroups = slices.Compact(cleanGroups)
	if cleanGroups == nil {
		cleanGroups = []string{}
	}
	grpBytes, _ := json.Marshal(cleanGroups)

	var cleanDevs []int64
	for _, devID := range in.ActivatedByDevices {
		if devID > 0 {
			cleanDevs = append(cleanDevs, devID)
		}
	}
	slices.Sort(cleanDevs)
	cleanDevs = slices.Compact(cleanDevs)
	if cleanDevs == nil {
		cleanDevs = []int64{}
	}
	actBytes, _ := json.Marshal(cleanDevs)
	user := core.Current(c).Username

	if in.ID > 0 {
		res := s.DB.Exec(
			`update vpn_route_rules set name=?, cidr=?, active=?, activated_for_admin=?, activated_by_groups=?::jsonb, activated_by_devices=?::jsonb, updated_at=now() where id=? and device_id=?`,
			name, cidr, in.Active, in.ActivatedForAdmin, string(grpBytes), string(actBytes), in.ID, id,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fiber.ErrNotFound
		}
	} else {
		row := s.DB.Raw(
			`insert into vpn_route_rules(device_id, name, cidr, active, activated_for_admin, activated_by_groups, activated_by_devices, created_by)
			 values(?,?,?,?,?,?::jsonb,?::jsonb,?) returning id`,
			id, name, cidr, in.Active, in.ActivatedForAdmin, string(grpBytes), string(actBytes), user,
		).Row()
		if err := row.Scan(&in.ID); err != nil {
			return err
		}
	}
	in.DeviceID = id
	in.Name = name
	in.CIDR = cidr
	in.ActivatedByGroups = cleanGroups
	in.ActivatedByDevices = cleanDevs
	in.CreatedBy = user
	in.UpdatedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	s.RecordEvent(core.AuditInput{
		Username: user, Device: id, Action: "network.vpn_route.rule_save " + cidr,
		Category: events.CatSysMgmt,
		Metadata: map[string]any{"rule_id": in.ID, "cidr": cidr, "active": in.Active, "activated_for_admin": in.ActivatedForAdmin, "activated_by_groups": cleanGroups, "activated_by_devices": cleanDevs},
	})
	return c.JSON(in)
}

func (s *Handler) deleteVPNRouteRule(c fiber.Ctx) error {
	return s.deleteDeviceRule(c, "vpn_route_rules", "network.vpn_route.rule_delete")
}

func (s *Handler) listActiveVPNRoutes(c fiber.Ctx) error {
	rows, err := s.DB.Raw(
		`select id, device_id, name, cidr, active, activated_for_admin, activated_by_groups::text, activated_by_devices::text, created_by, to_char(updated_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS')
		 from vpn_route_rules where active=true order by device_id asc, id asc`).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []protocol.VPNRouteRule{}
	for rows.Next() {
		var r protocol.VPNRouteRule
		var grpJSON, actJSON string
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.Name, &r.CIDR, &r.Active, &r.ActivatedForAdmin, &grpJSON, &actJSON, &r.CreatedBy, &r.UpdatedAt); err != nil {
			return err
		}
		ok, err := s.CanOperate(c, r.DeviceID)
		if err != nil || !ok {
			continue
		}
		_ = json.Unmarshal([]byte(grpJSON), &r.ActivatedByGroups)
		if r.ActivatedByGroups == nil {
			r.ActivatedByGroups = []string{}
		}
		_ = json.Unmarshal([]byte(actJSON), &r.ActivatedByDevices)
		if r.ActivatedByDevices == nil {
			r.ActivatedByDevices = []int64{}
		}
		out = append(out, r)
	}
	return c.JSON(out)
}
