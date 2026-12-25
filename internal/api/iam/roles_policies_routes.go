package iam

import (
	"encoding/json"
	"fmt"
	"noduno/internal/api/core"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
)

func (s *Handler) listAccountGroups(c fiber.Ctx) error {
	var rows []struct {
		ID          int64
		Name        string
		Description string
		ParentID    *int64
		ParentName  string
		Owner       string
		CreatedAt   string
	}
	q := `select g.id, g.name, g.description, g.parent_id, coalesce(p.name, '') as parent_name, g.owner,
		to_char(g.created_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') as created_at
		from account_groups g left join account_groups p on p.id=g.parent_id order by g.name`
	if err := s.DB.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.AccountGroup, 0, len(rows))
	for _, r := range rows {
		var members []string
		_ = s.DB.Raw("select username from account_group_members where group_id=? order by username", r.ID).Scan(&members).Error
		var roles []protocol.RoleAssignment
		_ = s.DB.Raw(`select gr.role_id, rl.name as role_name, gr.scope_type, gr.scope_id
			from group_roles gr join roles rl on rl.id=gr.role_id where gr.group_id=?`, r.ID).Scan(&roles).Error
		out = append(out, protocol.AccountGroup{
			ID: r.ID, Name: r.Name, Description: r.Description, ParentID: r.ParentID, ParentName: r.ParentName,
			Owner: r.Owner, Members: members, Roles: roles, CreatedAt: r.CreatedAt,
		})
	}
	return c.JSON(out)
}

func (s *Handler) saveAccountGroup(c fiber.Ctx) error {
	var in protocol.AccountGroup
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Name) == "" {
		return fiber.ErrBadRequest
	}
	if in.Owner == "" {
		in.Owner = core.Current(c).Username
	}
	if in.ID > 0 {

		if in.ParentID != nil {
			if *in.ParentID == in.ID {
				return fiber.NewError(400, "Group cannot be its own parent")
			}
			cur := *in.ParentID
			for steps := 0; steps < 32; steps++ {
				var next *int64
				_ = s.DB.Raw("select parent_id from account_groups where id=?", cur).Scan(&next).Error
				if next == nil {
					break
				}
				if *next == in.ID {
					return fiber.NewError(400, "Circular group nesting detected")
				}
				cur = *next
			}
		}
		if err := s.DB.Exec("update account_groups set name=?, description=?, parent_id=?, owner=? where id=?",
			strings.TrimSpace(in.Name), in.Description, in.ParentID, in.Owner, in.ID).Error; err != nil {
			return err
		}
		s.RecordAudit(core.Current(c).Username, 0, "iam.group.update "+in.Name, "", "ok", "")
		return c.JSON(in)
	}
	var id int64
	if err := s.DB.Raw("insert into account_groups(name, description, parent_id, owner) values(?,?,?,?) returning id",
		strings.TrimSpace(in.Name), in.Description, in.ParentID, in.Owner).Scan(&id).Error; err != nil {
		return err
	}
	in.ID = id
	s.RecordAudit(core.Current(c).Username, 0, "iam.group.create "+in.Name, "", "ok", "")
	return c.JSON(in)
}

func (s *Handler) deleteByID(c fiber.Ctx, table, auditPrefix string) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	if err := core.Changed(s.DB.Exec("delete from "+table+" where id=?", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("%s id=%d", auditPrefix, id), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) deleteAccountGroup(c fiber.Ctx) error {
	return s.deleteByID(c, "account_groups", "iam.group.delete")
}

func (s *Handler) addGroupMember(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var body struct{ Username string }
	if !core.ReadJSON(c, &body) || body.Username == "" {
		return fiber.ErrBadRequest
	}
	if err := s.DB.Exec("insert into account_group_members(group_id, username) values(?,?) on conflict do nothing", id, body.Username).Error; err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.group.add_member group=%d user=%s", id, body.Username), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) removeGroupMember(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	user := c.Params("username")
	_ = s.DB.Exec("delete from account_group_members where group_id=? and username=?", id, user).Error
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.group.remove_member group=%d user=%s", id, user), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) assignGroupRole(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var in protocol.RoleAssignment
	if !core.ReadJSON(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.DB.Exec("insert into group_roles(group_id, role_id, scope_type, scope_id) values(?,?,?,?) on conflict do nothing",
		id, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.group.assign_role group=%d role=%d", id, in.RoleID), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) listRoles(c fiber.Ctx) error {
	var rows []struct {
		ID          int64
		Name        string
		Description string
		System      bool
		Permissions string
	}
	if err := s.DB.Raw("select id, name, description, system, permissions::text as permissions from roles order by system desc, name").Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.Role, 0, len(rows))
	for _, r := range rows {
		var perms []string
		_ = json.Unmarshal([]byte(r.Permissions), &perms)
		out = append(out, protocol.Role{ID: r.ID, Name: r.Name, Description: r.Description, System: r.System, Permissions: perms})
	}
	return c.JSON(out)
}

func (s *Handler) saveRole(c fiber.Ctx) error {
	var in protocol.Role
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Name) == "" {
		return fiber.ErrBadRequest
	}
	for _, p := range in.Permissions {
		if !permissions.Valid(p) {
			return fiber.NewError(400, "Unknown permission: "+p)
		}
	}
	raw, _ := json.Marshal(in.Permissions)
	if in.ID > 0 {
		var sys bool
		_ = s.DB.Raw("select system from roles where id=?", in.ID).Scan(&sys).Error
		if sys && in.Name == "Super Administrator" {
			return fiber.NewError(403, "Super Administrator system role cannot be modified")
		}
		if err := s.DB.Exec("update roles set name=?, description=?, permissions=?::jsonb where id=?",
			strings.TrimSpace(in.Name), in.Description, string(raw), in.ID).Error; err != nil {
			return err
		}
		s.RecordAudit(core.Current(c).Username, 0, "iam.role.update "+in.Name, "", "ok", "")
		return c.JSON(in)
	}
	var id int64
	if err := s.DB.Raw("insert into roles(name, description, system, permissions) values(?,?,false,?::jsonb) returning id",
		strings.TrimSpace(in.Name), in.Description, string(raw)).Scan(&id).Error; err != nil {
		return err
	}
	in.ID = id
	s.RecordAudit(core.Current(c).Username, 0, "iam.role.create "+in.Name, "", "ok", "")
	return c.JSON(in)
}

func (s *Handler) deleteRole(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var sys bool
	_ = s.DB.Raw("select system from roles where id=?", id).Scan(&sys).Error
	if sys {
		return fiber.NewError(403, "System roles cannot be deleted")
	}
	if err := core.Changed(s.DB.Exec("delete from roles where id=? and system=false", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.role.delete id=%d", id), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) listPolicies(c fiber.Ctx) error {
	var rows []struct {
		ID          int64
		Name        string
		Description string
		Effect      string
		Permissions string
		ScopeType   string
		ScopeID     string
		Conditions  string
		Priority    int
		Enabled     bool
		UpdatedAt   string
	}
	q := `select id, name, description, effect, permissions::text as permissions, scope_type, scope_id,
		conditions::text as conditions, priority, enabled, to_char(updated_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') as updated_at
		from policies order by priority, name`
	if err := s.DB.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.Policy, 0, len(rows))
	for _, r := range rows {
		var perms []string
		var cond protocol.PolicyCondition
		_ = json.Unmarshal([]byte(r.Permissions), &perms)
		_ = json.Unmarshal([]byte(r.Conditions), &cond)
		var subs []protocol.PolicySubject
		_ = s.DB.Raw("select subject_type, subject_id from policy_bindings where policy_id=?", r.ID).Scan(&subs).Error
		out = append(out, protocol.Policy{
			ID: r.ID, Name: r.Name, Description: r.Description, Effect: r.Effect, Permissions: perms,
			ScopeType: r.ScopeType, ScopeID: r.ScopeID, Conditions: cond, Priority: r.Priority,
			Enabled: r.Enabled, Subjects: subs, UpdatedAt: r.UpdatedAt,
		})
	}
	return c.JSON(out)
}

func (s *Handler) savePolicy(c fiber.Ctx) error {
	var in protocol.Policy
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Name) == "" || (in.Effect != "allow" && in.Effect != "deny") || len(in.Permissions) == 0 {
		return fiber.ErrBadRequest
	}
	for _, p := range in.Permissions {
		if !permissions.Valid(p) {
			return fiber.NewError(400, "Unknown permission: "+p)
		}
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	permsJSON, _ := json.Marshal(in.Permissions)
	condJSON, _ := json.Marshal(in.Conditions)

	if in.ID > 0 {
		if err := s.DB.Exec(`update policies set name=?, description=?, effect=?, permissions=?::jsonb,
			scope_type=?, scope_id=?, conditions=?::jsonb, priority=?, enabled=?, updated_at=now() where id=?`,
			strings.TrimSpace(in.Name), in.Description, in.Effect, string(permsJSON),
			in.ScopeType, in.ScopeID, string(condJSON), in.Priority, in.Enabled, in.ID).Error; err != nil {
			return err
		}
	} else {
		if err := s.DB.Raw(`insert into policies(name, description, effect, permissions, scope_type, scope_id, conditions, priority, enabled, created_by)
			values(?,?,?,?::jsonb,?,?,?::jsonb,?,?,?) returning id`,
			strings.TrimSpace(in.Name), in.Description, in.Effect, string(permsJSON),
			in.ScopeType, in.ScopeID, string(condJSON), in.Priority, in.Enabled, core.Current(c).Username).Scan(&in.ID).Error; err != nil {
			return err
		}
	}
	_ = s.DB.Exec("delete from policy_bindings where policy_id=?", in.ID).Error
	for _, sub := range in.Subjects {
		if (sub.SubjectType == "user" || sub.SubjectType == "group" || sub.SubjectType == "role") && sub.SubjectID != "" {
			_ = s.DB.Exec("insert into policy_bindings(policy_id, subject_type, subject_id) values(?,?,?) on conflict do nothing",
				in.ID, sub.SubjectType, sub.SubjectID).Error
		}
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.policy.save %s effect=%s", in.Name, in.Effect), "", "ok", "")
	return c.JSON(in)
}

func (s *Handler) deletePolicy(c fiber.Ctx) error {
	return s.deleteByID(c, "policies", "iam.policy.delete")
}

func (s *Handler) simulatePermission(c fiber.Ctx) error {
	var req protocol.SimulateRequest
	if !core.ReadJSON(c, &req) || req.Username == "" || !permissions.Valid(req.Permission) {
		return fiber.ErrBadRequest
	}
	return c.JSON(s.EvaluatePermission(req.Username, req.Permission, req.ScopeType, req.ScopeID))
}
