package network

import (
	"encoding/json"
	"net"
	"noduno/internal/api/core"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

func (s *Handler) listPortForwardRules(c fiber.Ctx) error {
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
		`select id, device_id, name, local_port, remote_host, remote_port, active, activated_for_admin, activated_by_groups::text, activated_by_devices::text, created_by, to_char(updated_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS')
		 from port_forward_rules where device_id=? order by id asc`, id).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []protocol.PortForwardRule{}
	for rows.Next() {
		var r protocol.PortForwardRule
		var grpJSON, actJSON string
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.Name, &r.LocalPort, &r.RemoteHost, &r.RemotePort, &r.Active, &r.ActivatedForAdmin, &grpJSON, &actJSON, &r.CreatedBy, &r.UpdatedAt); err != nil {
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

func (s *Handler) savePortForwardRule(c fiber.Ctx) error {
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
	var in protocol.PortForwardRule
	if !core.ReadJSON(c, &in) {
		return fiber.ErrBadRequest
	}
	if in.RemotePort < 1 || in.RemotePort > 65535 || in.LocalPort < 0 || in.LocalPort > 65535 {
		return fiber.NewError(400, "ports must be within 1..65535 (local port 0 for auto)")
	}
	host := strings.TrimSpace(in.RemoteHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip == nil && strings.ContainsAny(host, " \t/\\") {
		return fiber.NewError(400, "invalid remote host")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = host + ":" + strconv.Itoa(in.RemotePort)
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
			`update port_forward_rules set name=?, local_port=?, remote_host=?, remote_port=?, active=?, activated_for_admin=?, activated_by_groups=?::jsonb, activated_by_devices=?::jsonb, updated_at=now() where id=? and device_id=?`,
			name, in.LocalPort, host, in.RemotePort, in.Active, in.ActivatedForAdmin, string(grpBytes), string(actBytes), in.ID, id,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fiber.ErrNotFound
		}
	} else {
		row := s.DB.Raw(
			`insert into port_forward_rules(device_id, name, local_port, remote_host, remote_port, active, activated_for_admin, activated_by_groups, activated_by_devices, created_by)
			 values(?,?,?,?,?,?,?,?::jsonb,?::jsonb,?) returning id`,
			id, name, in.LocalPort, host, in.RemotePort, in.Active, in.ActivatedForAdmin, string(grpBytes), string(actBytes), user,
		).Row()
		if err := row.Scan(&in.ID); err != nil {
			return err
		}
	}
	in.DeviceID = id
	in.Name = name
	in.RemoteHost = host
	in.ActivatedByGroups = cleanGroups
	in.ActivatedByDevices = cleanDevs
	in.CreatedBy = user
	in.UpdatedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	s.RecordEvent(core.AuditInput{
		Username: user, Device: id, Action: "network.port_forward.rule_save " + name,
		Category: events.CatSysMgmt,
		Metadata: map[string]any{"rule_id": in.ID, "local_port": in.LocalPort, "remote_host": host, "remote_port": in.RemotePort, "active": in.Active, "activated_for_admin": in.ActivatedForAdmin, "activated_by_groups": cleanGroups, "activated_by_devices": cleanDevs},
	})
	return c.JSON(in)
}

func (s *Handler) deleteDeviceRule(c fiber.Ctx, table, auditAction string) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	ruleID, err := strconv.ParseInt(c.Params("ruleId"), 10, 64)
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
	res := s.DB.Exec("delete from "+table+" where id=? and device_id=?", ruleID, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fiber.ErrNotFound
	}
	s.RecordEvent(core.AuditInput{
		Username: core.Current(c).Username, Device: id, Action: auditAction,
		Category: events.CatSysMgmt, Metadata: map[string]any{"rule_id": ruleID},
	})
	return c.SendStatus(204)
}

func (s *Handler) deletePortForwardRule(c fiber.Ctx) error {
	return s.deleteDeviceRule(c, "port_forward_rules", "network.port_forward.rule_delete")
}
