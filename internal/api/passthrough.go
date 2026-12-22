package api

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/events"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
)

func (s server) listPeripheralClaims(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	var rows []protocol.PeripheralClaim
	q := `select id, device_id, peripheral_id, peripheral_name, kind, direction, mount_point, claimed_by,
		to_char(claimed_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as claimed_at
		from peripheral_claims where device_id=? order by id desc`
	if err := s.db.Raw(q, id).Scan(&rows).Error; err != nil {
		return err
	}
	if rows == nil {
		rows = []protocol.PeripheralClaim{}
	}
	return c.JSON(rows)
}

func (s server) claimPeripheral(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	actor := current(c)
	dec := s.evaluatePermission(actor.Username, permissions.PermHardwareManage, permissions.ScopeDevice, fmt.Sprint(id))
	if !dec.Allowed {
		return fiber.NewError(403, dec.Reason)
	}
	var in protocol.PeripheralClaim
	if !read(c, &in) || strings.TrimSpace(in.PeripheralID) == "" {
		return fiber.ErrBadRequest
	}
	in.PeripheralID = strings.TrimSpace(in.PeripheralID)
	in.PeripheralName = strings.TrimSpace(in.PeripheralName)
	if in.Kind == "" {
		in.Kind = "storage"
	}
	if in.Direction == "" {
		in.Direction = "remote_to_local"
	}

	var existing struct {
		ID        int64
		ClaimedBy string
	}
	if err := s.db.Raw("select id, claimed_by from peripheral_claims where device_id=? and peripheral_id=?", id, in.PeripheralID).Scan(&existing).Error; err == nil && existing.ID > 0 {
		if existing.ClaimedBy != actor.Username {
			return fiber.NewError(409, "Peripheral is already claimed by "+existing.ClaimedBy)
		}
		var cur protocol.PeripheralClaim
		_ = s.db.Raw(`select id, device_id, peripheral_id, peripheral_name, kind, direction, mount_point, claimed_by,
			to_char(claimed_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as claimed_at
			from peripheral_claims where id=?`, existing.ID).Scan(&cur).Error
		return c.JSON(cur)
	}

	var out protocol.PeripheralClaim
	err = s.db.Raw(`insert into peripheral_claims(device_id, peripheral_id, peripheral_name, kind, direction, mount_point, claimed_by)
		values(?,?,?,?,?,?,?)
		returning id, device_id, peripheral_id, peripheral_name, kind, direction, mount_point, claimed_by,
		to_char(claimed_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as claimed_at`,
		id, in.PeripheralID, in.PeripheralName, in.Kind, in.Direction, in.MountPoint, actor.Username).Scan(&out).Error
	if err != nil {
		return fiber.NewError(409, "Peripheral is already claimed by another operator")
	}
	s.recordEvent(auditInput{
		Username: actor.Username,
		Action:   "peripheral.claim " + in.PeripheralName,
		Result:   "ok",
		Category: events.CatSysMgmt,
		Metadata: map[string]any{"device_id": id, "peripheral_id": in.PeripheralID, "kind": in.Kind, "direction": in.Direction, "mount_point": in.MountPoint},
	})
	return c.JSON(out)
}

func (s server) releasePeripheralClaim(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	claimID, err := strconv.ParseInt(c.Params("claimId"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	actor := current(c)
	var existing struct {
		ID             int64
		PeripheralName string
		ClaimedBy      string
	}
	if err := s.db.Raw("select id, peripheral_name, claimed_by from peripheral_claims where id=? and device_id=?", claimID, id).Scan(&existing).Error; err != nil || existing.ID == 0 {
		return fiber.ErrNotFound
	}
	if existing.ClaimedBy != actor.Username && !actor.Admin {
		return fiber.NewError(403, "Only "+existing.ClaimedBy+" or an administrator can release this peripheral")
	}
	if err := s.db.Exec("delete from peripheral_claims where id=? and device_id=?", claimID, id).Error; err != nil {
		return err
	}
	s.recordEvent(auditInput{
		Username: actor.Username,
		Action:   "peripheral.release " + existing.PeripheralName,
		Result:   "ok",
		Category: events.CatSysMgmt,
		Metadata: map[string]any{"device_id": id, "claim_id": claimID, "previous_owner": existing.ClaimedBy},
	})
	return c.SendStatus(204)
}
