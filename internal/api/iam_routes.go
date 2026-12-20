package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
)

func (s server) requirePerm(perm string) fiber.Handler {
	return func(c fiber.Ctx) error {
		dec := s.evaluatePermission(current(c).Username, perm, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			return fiber.NewError(403, dec.Reason)
		}
		return c.Next()
	}
}

func (s server) listPermissions(c fiber.Ctx) error {
	return c.JSON(permissions.Catalog())
}

func (s server) listIAMAccounts(c fiber.Ctx) error {
	var rows []struct {
		Username     string
		DisplayName  string
		Email        string
		Status       string
		Admin        bool
		Notes        string
		CreatedAt    string
		LastLogin    string
		LastActivity string
		ExpiresAt    string
		Sessions     int
	}
	q := `select u.username, u.display_name, u.email, u.status, u.admin, u.notes,
		to_char(u.created_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') as created_at,
		coalesce(to_char(u.last_login at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as last_login,
		coalesce(to_char(u.last_activity at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as last_activity,
		coalesce(to_char(u.expires_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as expires_at,
		(select count(*) from sessions s where s.username=u.username and s.expires>now()) as sessions
		from users u order by u.username`
	if err := s.db.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.IAMAccount, 0, len(rows))
	for _, r := range rows {
		var groups []string
		_ = s.db.Raw(`select ag.name from account_group_members m join account_groups ag on ag.id=m.group_id where m.username=? order by ag.name`, r.Username).Scan(&groups).Error
		var roles []protocol.RoleAssignment
		_ = s.db.Raw(`select ur.role_id, rl.name as role_name, ur.scope_type, ur.scope_id
			from user_roles ur join roles rl on rl.id=ur.role_id where ur.username=? order by rl.name`, r.Username).Scan(&roles).Error
		var directPerms []protocol.DirectPermission
		_ = s.db.Raw(`select permission, effect, scope_type, scope_id
			from user_permissions where username=? order by permission, scope_type, scope_id`, r.Username).Scan(&directPerms).Error
		out = append(out, protocol.IAMAccount{
			Username: r.Username, DisplayName: r.DisplayName, Email: r.Email, Status: r.Status,
			Admin: r.Admin, Notes: r.Notes, CreatedAt: r.CreatedAt, LastLogin: r.LastLogin,
			LastActivity: r.LastActivity, ExpiresAt: r.ExpiresAt, Groups: groups, Roles: roles,
			DirectPermissions: directPerms, Sessions: r.Sessions,
		})
	}
	return c.JSON(out)
}

func (s server) updateIAMAccount(c fiber.Ctx) error {
	target := c.Params("username")
	actor := current(c)
	var in protocol.IAMAccountUpdate
	if !read(c, &in) {
		return fiber.ErrBadRequest
	}
	switch in.Status {
	case "", "active", "disabled", "suspended", "pending", "expired":
	default:
		return fiber.ErrBadRequest
	}
	if in.Status == "" {
		in.Status = "active"
	}

	// Privilege escalation & last-admin protection.
	if in.Admin != nil {
		if target == actor.Username && *in.Admin && !actor.Admin {
			return fiber.NewError(403, "Cannot self-promote to administrator")
		}
		if !actor.Admin {
			return fiber.NewError(403, "Only administrators can change admin privilege")
		}
		if !*in.Admin || in.Status != "active" {
			var otherAdmins int64
			_ = s.db.Raw("select count(*) from users where admin=true and status='active' and username<>?", target).Scan(&otherAdmins).Error
			if otherAdmins == 0 {
				return fiber.NewError(409, "Cannot remove or disable the last active administrator")
			}
		}
	} else if in.Status != "active" {
		var isAdmin bool
		_ = s.db.Raw("select admin from users where username=?", target).Scan(&isAdmin).Error
		if isAdmin {
			var otherAdmins int64
			_ = s.db.Raw("select count(*) from users where admin=true and status='active' and username<>?", target).Scan(&otherAdmins).Error
			if otherAdmins == 0 {
				return fiber.NewError(409, "Cannot disable the last active administrator")
			}
		}
	}

	if in.Admin != nil {
		if err := changed(s.db.Exec("update users set display_name=?, email=?, status=?, notes=?, admin=? where username=?",
			in.DisplayName, in.Email, in.Status, in.Notes, *in.Admin, target), fiber.ErrNotFound); err != nil {
			return err
		}
	} else {
		if err := changed(s.db.Exec("update users set display_name=?, email=?, status=?, notes=? where username=?",
			in.DisplayName, in.Email, in.Status, in.Notes, target), fiber.ErrNotFound); err != nil {
			return err
		}
	}
	if in.Status != "active" {
		_ = s.db.Exec("delete from sessions where username=?", target).Error
	}
	s.recordAudit(actor.Username, 0, fmt.Sprintf("iam.account.update %s status=%s", target, in.Status), "", "ok", "")
	s.changes.notify()
	return c.SendStatus(204)
}

func (s server) revokeAccountSessions(c fiber.Ctx) error {
	target := c.Params("username")
	_ = s.db.Exec("delete from sessions where username=?", target).Error
	s.recordAudit(current(c).Username, 0, "iam.account.revoke_sessions "+target, "", "ok", "")
	return c.SendStatus(204)
}

func (s server) accountEffective(c fiber.Ctx) error {
	target := c.Params("username")
	scopeType := c.Query("scope_type", "global")
	scopeID := c.Query("scope_id", "")
	cat := permissions.Catalog()
	out := make([]protocol.EffectiveDecision, 0, len(cat))
	for _, p := range cat {
		out = append(out, s.evaluatePermission(target, p.ID, scopeType, scopeID))
	}
	return c.JSON(out)
}

func (s server) assignUserRole(c fiber.Ctx) error {
	target := c.Params("username")
	if target == current(c).Username && !current(c).Admin {
		return fiber.NewError(403, "Cannot modify your own roles")
	}
	var in protocol.RoleAssignment
	if !read(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.db.Exec(`insert into user_roles(username, role_id, scope_type, scope_id) values(?,?,?,?)
		on conflict do nothing`, target, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.role.assign %s role=%d scope=%s:%s", target, in.RoleID, in.ScopeType, in.ScopeID), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) removeUserRole(c fiber.Ctx) error {
	target := c.Params("username")
	var in protocol.RoleAssignment
	if !read(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	_ = s.db.Exec("delete from user_roles where username=? and role_id=? and scope_type=? and scope_id=?",
		target, in.RoleID, in.ScopeType, in.ScopeID).Error
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.role.remove %s role=%d", target, in.RoleID), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) setDirectPermission(c fiber.Ctx) error {
	target := c.Params("username")
	if target == current(c).Username && !current(c).Admin {
		return fiber.NewError(403, "Cannot grant yourself direct permissions")
	}
	var in protocol.DirectPermission
	if !read(c, &in) || !validPermission(in.Permission) || (in.Effect != "allow" && in.Effect != "deny") {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.db.Exec(`insert into user_permissions(username, permission, effect, scope_type, scope_id)
		values(?,?,?,?,?) on conflict(username, permission, scope_type, scope_id) do update set effect=excluded.effect`,
		target, in.Permission, in.Effect, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.perm.%s %s %s", in.Effect, target, in.Permission), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) removeDirectPermission(c fiber.Ctx) error {
	target := c.Params("username")
	if target == current(c).Username && !current(c).Admin {
		return fiber.NewError(403, "Cannot modify your own permissions")
	}
	var in protocol.DirectPermission
	if !read(c, &in) || strings.TrimSpace(in.Permission) == "" {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	_ = s.db.Exec("delete from user_permissions where username=? and permission=? and scope_type=? and scope_id=?",
		target, in.Permission, in.ScopeType, in.ScopeID).Error
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.perm.remove %s %s scope=%s:%s", target, in.Permission, in.ScopeType, in.ScopeID), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) bulkAccounts(c fiber.Ctx) error {
	var in protocol.BulkAccountRequest
	if !read(c, &in) || len(in.Usernames) == 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	actor := current(c).Username
	outcomes := make([]protocol.BulkAccountOutcome, 0, len(in.Usernames))
	for _, u := range in.Usernames {
		res := protocol.BulkAccountOutcome{Username: u, OK: true, Message: "Done"}
		switch in.Action {
		case "enable":
			if err := s.db.Exec("update users set status='active' where username=?", u).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "disable", "suspend":
			var isAdmin bool
			_ = s.db.Raw("select admin from users where username=?", u).Scan(&isAdmin).Error
			if isAdmin {
				var others int64
				_ = s.db.Raw("select count(*) from users where admin=true and status='active' and username<>?", u).Scan(&others).Error
				if others == 0 {
					res.OK, res.Message = false, "Protected: last active administrator"
					outcomes = append(outcomes, res)
					continue
				}
			}
			st := "disabled"
			if in.Action == "suspend" {
				st = "suspended"
			}
			_ = s.db.Exec("update users set status=? where username=?", st, u).Error
			_ = s.db.Exec("delete from sessions where username=?", u).Error
		case "revoke_sessions":
			_ = s.db.Exec("delete from sessions where username=?", u).Error
		case "add_group":
			if err := s.db.Exec("insert into account_group_members(group_id, username) values(?,?) on conflict do nothing", in.GroupID, u).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "remove_group":
			_ = s.db.Exec("delete from account_group_members where group_id=? and username=?", in.GroupID, u).Error
		case "assign_role":
			if err := s.db.Exec("insert into user_roles(username, role_id, scope_type, scope_id) values(?,?,?,?) on conflict do nothing",
				u, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "remove_role":
			_ = s.db.Exec("delete from user_roles where username=? and role_id=?", u, in.RoleID).Error
		default:
			res.OK, res.Message = false, "unknown action"
		}
		outcomes = append(outcomes, res)
	}
	s.recordAudit(actor, 0, fmt.Sprintf("iam.accounts.bulk %s count=%d", in.Action, len(in.Usernames)), "", "ok", "")
	s.changes.notify()
	return c.JSON(outcomes)
}

func (s server) listAccountGroups(c fiber.Ctx) error {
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
	if err := s.db.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.AccountGroup, 0, len(rows))
	for _, r := range rows {
		var members []string
		_ = s.db.Raw("select username from account_group_members where group_id=? order by username", r.ID).Scan(&members).Error
		var roles []protocol.RoleAssignment
		_ = s.db.Raw(`select gr.role_id, rl.name as role_name, gr.scope_type, gr.scope_id
			from group_roles gr join roles rl on rl.id=gr.role_id where gr.group_id=?`, r.ID).Scan(&roles).Error
		out = append(out, protocol.AccountGroup{
			ID: r.ID, Name: r.Name, Description: r.Description, ParentID: r.ParentID, ParentName: r.ParentName,
			Owner: r.Owner, Members: members, Roles: roles, CreatedAt: r.CreatedAt,
		})
	}
	return c.JSON(out)
}

func (s server) saveAccountGroup(c fiber.Ctx) error {
	var in protocol.AccountGroup
	if !read(c, &in) || strings.TrimSpace(in.Name) == "" {
		return fiber.ErrBadRequest
	}
	if in.Owner == "" {
		in.Owner = current(c).Username
	}
	if in.ID > 0 {
		// Cycle detection for nested groups.
		if in.ParentID != nil {
			if *in.ParentID == in.ID {
				return fiber.NewError(400, "Group cannot be its own parent")
			}
			cur := *in.ParentID
			for steps := 0; steps < 32; steps++ {
				var next *int64
				_ = s.db.Raw("select parent_id from account_groups where id=?", cur).Scan(&next).Error
				if next == nil {
					break
				}
				if *next == in.ID {
					return fiber.NewError(400, "Circular group nesting detected")
				}
				cur = *next
			}
		}
		if err := s.db.Exec("update account_groups set name=?, description=?, parent_id=?, owner=? where id=?",
			strings.TrimSpace(in.Name), in.Description, in.ParentID, in.Owner, in.ID).Error; err != nil {
			return err
		}
		s.recordAudit(current(c).Username, 0, "iam.group.update "+in.Name, "", "ok", "")
		return c.JSON(in)
	}
	var id int64
	if err := s.db.Raw("insert into account_groups(name, description, parent_id, owner) values(?,?,?,?) returning id",
		strings.TrimSpace(in.Name), in.Description, in.ParentID, in.Owner).Scan(&id).Error; err != nil {
		return err
	}
	in.ID = id
	s.recordAudit(current(c).Username, 0, "iam.group.create "+in.Name, "", "ok", "")
	return c.JSON(in)
}

func (s server) deleteAccountGroup(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	if err := changed(s.db.Exec("delete from account_groups where id=?", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.group.delete id=%d", id), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) addGroupMember(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var body struct{ Username string }
	if !read(c, &body) || body.Username == "" {
		return fiber.ErrBadRequest
	}
	if err := s.db.Exec("insert into account_group_members(group_id, username) values(?,?) on conflict do nothing", id, body.Username).Error; err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.group.add_member group=%d user=%s", id, body.Username), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) removeGroupMember(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	user := c.Params("username")
	_ = s.db.Exec("delete from account_group_members where group_id=? and username=?", id, user).Error
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.group.remove_member group=%d user=%s", id, user), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) assignGroupRole(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var in protocol.RoleAssignment
	if !read(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.db.Exec("insert into group_roles(group_id, role_id, scope_type, scope_id) values(?,?,?,?) on conflict do nothing",
		id, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.group.assign_role group=%d role=%d", id, in.RoleID), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) listRoles(c fiber.Ctx) error {
	var rows []struct {
		ID          int64
		Name        string
		Description string
		System      bool
		Permissions string
	}
	if err := s.db.Raw("select id, name, description, system, permissions::text as permissions from roles order by system desc, name").Scan(&rows).Error; err != nil {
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

func (s server) saveRole(c fiber.Ctx) error {
	var in protocol.Role
	if !read(c, &in) || strings.TrimSpace(in.Name) == "" {
		return fiber.ErrBadRequest
	}
	for _, p := range in.Permissions {
		if !validPermission(p) {
			return fiber.NewError(400, "Unknown permission: "+p)
		}
	}
	raw, _ := json.Marshal(in.Permissions)
	if in.ID > 0 {
		var sys bool
		_ = s.db.Raw("select system from roles where id=?", in.ID).Scan(&sys).Error
		if sys && in.Name == "Super Administrator" {
			return fiber.NewError(403, "Super Administrator system role cannot be modified")
		}
		if err := s.db.Exec("update roles set name=?, description=?, permissions=?::jsonb where id=?",
			strings.TrimSpace(in.Name), in.Description, string(raw), in.ID).Error; err != nil {
			return err
		}
		s.recordAudit(current(c).Username, 0, "iam.role.update "+in.Name, "", "ok", "")
		return c.JSON(in)
	}
	var id int64
	if err := s.db.Raw("insert into roles(name, description, system, permissions) values(?,?,false,?::jsonb) returning id",
		strings.TrimSpace(in.Name), in.Description, string(raw)).Scan(&id).Error; err != nil {
		return err
	}
	in.ID = id
	s.recordAudit(current(c).Username, 0, "iam.role.create "+in.Name, "", "ok", "")
	return c.JSON(in)
}

func (s server) deleteRole(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var sys bool
	_ = s.db.Raw("select system from roles where id=?", id).Scan(&sys).Error
	if sys {
		return fiber.NewError(403, "System roles cannot be deleted")
	}
	if err := changed(s.db.Exec("delete from roles where id=? and system=false", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.role.delete id=%d", id), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) listPolicies(c fiber.Ctx) error {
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
	if err := s.db.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.Policy, 0, len(rows))
	for _, r := range rows {
		var perms []string
		var cond protocol.PolicyCondition
		_ = json.Unmarshal([]byte(r.Permissions), &perms)
		_ = json.Unmarshal([]byte(r.Conditions), &cond)
		var subs []protocol.PolicySubject
		_ = s.db.Raw("select subject_type, subject_id from policy_bindings where policy_id=?", r.ID).Scan(&subs).Error
		out = append(out, protocol.Policy{
			ID: r.ID, Name: r.Name, Description: r.Description, Effect: r.Effect, Permissions: perms,
			ScopeType: r.ScopeType, ScopeID: r.ScopeID, Conditions: cond, Priority: r.Priority,
			Enabled: r.Enabled, Subjects: subs, UpdatedAt: r.UpdatedAt,
		})
	}
	return c.JSON(out)
}

func (s server) savePolicy(c fiber.Ctx) error {
	var in protocol.Policy
	if !read(c, &in) || strings.TrimSpace(in.Name) == "" || (in.Effect != "allow" && in.Effect != "deny") || len(in.Permissions) == 0 {
		return fiber.ErrBadRequest
	}
	for _, p := range in.Permissions {
		if !validPermission(p) {
			return fiber.NewError(400, "Unknown permission: "+p)
		}
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	permsJSON, _ := json.Marshal(in.Permissions)
	condJSON, _ := json.Marshal(in.Conditions)

	if in.ID > 0 {
		if err := s.db.Exec(`update policies set name=?, description=?, effect=?, permissions=?::jsonb,
			scope_type=?, scope_id=?, conditions=?::jsonb, priority=?, enabled=?, updated_at=now() where id=?`,
			strings.TrimSpace(in.Name), in.Description, in.Effect, string(permsJSON),
			in.ScopeType, in.ScopeID, string(condJSON), in.Priority, in.Enabled, in.ID).Error; err != nil {
			return err
		}
	} else {
		if err := s.db.Raw(`insert into policies(name, description, effect, permissions, scope_type, scope_id, conditions, priority, enabled, created_by)
			values(?,?,?,?::jsonb,?,?,?::jsonb,?,?,?) returning id`,
			strings.TrimSpace(in.Name), in.Description, in.Effect, string(permsJSON),
			in.ScopeType, in.ScopeID, string(condJSON), in.Priority, in.Enabled, current(c).Username).Scan(&in.ID).Error; err != nil {
			return err
		}
	}
	_ = s.db.Exec("delete from policy_bindings where policy_id=?", in.ID).Error
	for _, sub := range in.Subjects {
		if (sub.SubjectType == "user" || sub.SubjectType == "group" || sub.SubjectType == "role") && sub.SubjectID != "" {
			_ = s.db.Exec("insert into policy_bindings(policy_id, subject_type, subject_id) values(?,?,?) on conflict do nothing",
				in.ID, sub.SubjectType, sub.SubjectID).Error
		}
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.policy.save %s effect=%s", in.Name, in.Effect), "", "ok", "")
	return c.JSON(in)
}

func (s server) deletePolicy(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	if err := changed(s.db.Exec("delete from policies where id=?", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.recordAudit(current(c).Username, 0, fmt.Sprintf("iam.policy.delete id=%d", id), "", "ok", "")
	return c.SendStatus(204)
}

func (s server) simulatePermission(c fiber.Ctx) error {
	var req protocol.SimulateRequest
	if !read(c, &req) || req.Username == "" || !validPermission(req.Permission) {
		return fiber.ErrBadRequest
	}
	return c.JSON(s.evaluatePermission(req.Username, req.Permission, req.ScopeType, req.ScopeID))
}
