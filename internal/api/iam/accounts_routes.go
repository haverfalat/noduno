package iam

import (
	"fmt"
	"noduno/internal/api/core"
	"strings"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
)

func (s *Handler) listPermissions(c fiber.Ctx) error {
	return c.JSON(permissions.Catalog())
}

func (s *Handler) listIAMAccounts(c fiber.Ctx) error {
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
	if err := s.DB.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.IAMAccount, 0, len(rows))
	for _, r := range rows {
		var groups []string
		_ = s.DB.Raw(`select ag.name from account_group_members m join account_groups ag on ag.id=m.group_id where m.username=? order by ag.name`, r.Username).Scan(&groups).Error
		var roles []protocol.RoleAssignment
		_ = s.DB.Raw(`select ur.role_id, rl.name as role_name, ur.scope_type, ur.scope_id
			from user_roles ur join roles rl on rl.id=ur.role_id where ur.username=? order by rl.name`, r.Username).Scan(&roles).Error
		var directPerms []protocol.DirectPermission
		_ = s.DB.Raw(`select permission, effect, scope_type, scope_id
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

func (s *Handler) updateIAMAccount(c fiber.Ctx) error {
	target := c.Params("username")
	actor := core.Current(c)
	var in protocol.IAMAccountUpdate
	if !core.ReadJSON(c, &in) {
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

	if in.Admin != nil {
		if target == actor.Username && *in.Admin && !actor.Admin {
			return fiber.NewError(403, "Cannot self-promote to administrator")
		}
		if !actor.Admin {
			return fiber.NewError(403, "Only administrators can change admin privilege")
		}
		if !*in.Admin || in.Status != "active" {
			var otherAdmins int64
			_ = s.DB.Raw("select count(*) from users where admin=true and status='active' and username<>?", target).Scan(&otherAdmins).Error
			if otherAdmins == 0 {
				return fiber.NewError(409, "Cannot remove or disable the last active administrator")
			}
		}
	} else if in.Status != "active" {
		var isAdmin bool
		_ = s.DB.Raw("select admin from users where username=?", target).Scan(&isAdmin).Error
		if isAdmin {
			var otherAdmins int64
			_ = s.DB.Raw("select count(*) from users where admin=true and status='active' and username<>?", target).Scan(&otherAdmins).Error
			if otherAdmins == 0 {
				return fiber.NewError(409, "Cannot disable the last active administrator")
			}
		}
	}

	if in.Admin != nil {
		if err := core.Changed(s.DB.Exec("update users set display_name=?, email=?, status=?, notes=?, admin=? where username=?",
			in.DisplayName, in.Email, in.Status, in.Notes, *in.Admin, target), fiber.ErrNotFound); err != nil {
			return err
		}
	} else {
		if err := core.Changed(s.DB.Exec("update users set display_name=?, email=?, status=?, notes=? where username=?",
			in.DisplayName, in.Email, in.Status, in.Notes, target), fiber.ErrNotFound); err != nil {
			return err
		}
	}
	if in.Status != "active" {
		_ = s.DB.Exec("delete from sessions where username=?", target).Error
	}
	s.RecordAudit(actor.Username, 0, fmt.Sprintf("iam.account.update %s status=%s", target, in.Status), "", "ok", "")
	s.Changes.Notify()
	return c.SendStatus(204)
}

func (s *Handler) revokeAccountSessions(c fiber.Ctx) error {
	target := c.Params("username")
	_ = s.DB.Exec("delete from sessions where username=?", target).Error
	s.RecordAudit(core.Current(c).Username, 0, "iam.account.revoke_sessions "+target, "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) accountEffective(c fiber.Ctx) error {
	target := c.Params("username")
	scopeType := c.Query("scope_type", "global")
	scopeID := c.Query("scope_id", "")
	cat := permissions.Catalog()
	out := make([]protocol.EffectiveDecision, 0, len(cat))
	for _, p := range cat {
		out = append(out, s.EvaluatePermission(target, p.ID, scopeType, scopeID))
	}
	return c.JSON(out)
}

func (s *Handler) assignUserRole(c fiber.Ctx) error {
	target := c.Params("username")
	if target == core.Current(c).Username && !core.Current(c).Admin {
		return fiber.NewError(403, "Cannot modify your own roles")
	}
	var in protocol.RoleAssignment
	if !core.ReadJSON(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.DB.Exec(`insert into user_roles(username, role_id, scope_type, scope_id) values(?,?,?,?)
		on conflict do nothing`, target, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.role.assign %s role=%d scope=%s:%s", target, in.RoleID, in.ScopeType, in.ScopeID), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) removeUserRole(c fiber.Ctx) error {
	target := c.Params("username")
	var in protocol.RoleAssignment
	if !core.ReadJSON(c, &in) || in.RoleID <= 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	_ = s.DB.Exec("delete from user_roles where username=? and role_id=? and scope_type=? and scope_id=?",
		target, in.RoleID, in.ScopeType, in.ScopeID).Error
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.role.remove %s role=%d", target, in.RoleID), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) setDirectPermission(c fiber.Ctx) error {
	target := c.Params("username")
	if target == core.Current(c).Username && !core.Current(c).Admin {
		return fiber.NewError(403, "Cannot grant yourself direct permissions")
	}
	var in protocol.DirectPermission
	if !core.ReadJSON(c, &in) || !permissions.Valid(in.Permission) || (in.Effect != "allow" && in.Effect != "deny") {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	if err := s.DB.Exec(`insert into user_permissions(username, permission, effect, scope_type, scope_id)
		values(?,?,?,?,?) on conflict(username, permission, scope_type, scope_id) do update set effect=excluded.effect`,
		target, in.Permission, in.Effect, in.ScopeType, in.ScopeID).Error; err != nil {
		return err
	}
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.perm.%s %s %s", in.Effect, target, in.Permission), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) removeDirectPermission(c fiber.Ctx) error {
	target := c.Params("username")
	if target == core.Current(c).Username && !core.Current(c).Admin {
		return fiber.NewError(403, "Cannot modify your own permissions")
	}
	var in protocol.DirectPermission
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Permission) == "" {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	_ = s.DB.Exec("delete from user_permissions where username=? and permission=? and scope_type=? and scope_id=?",
		target, in.Permission, in.ScopeType, in.ScopeID).Error
	s.RecordAudit(core.Current(c).Username, 0, fmt.Sprintf("iam.perm.remove %s %s scope=%s:%s", target, in.Permission, in.ScopeType, in.ScopeID), "", "ok", "")
	return c.SendStatus(204)
}

func (s *Handler) bulkAccounts(c fiber.Ctx) error {
	var in protocol.BulkAccountRequest
	if !core.ReadJSON(c, &in) || len(in.Usernames) == 0 {
		return fiber.ErrBadRequest
	}
	if in.ScopeType == "" {
		in.ScopeType = "global"
	}
	actor := core.Current(c).Username
	outcomes := make([]protocol.BulkAccountOutcome, 0, len(in.Usernames))
	for _, u := range in.Usernames {
		res := protocol.BulkAccountOutcome{Username: u, OK: true, Message: "Done"}
		switch in.Action {
		case "enable":
			if err := s.DB.Exec("update users set status='active' where username=?", u).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "disable", "suspend":
			var isAdmin bool
			_ = s.DB.Raw("select admin from users where username=?", u).Scan(&isAdmin).Error
			if isAdmin {
				var others int64
				_ = s.DB.Raw("select count(*) from users where admin=true and status='active' and username<>?", u).Scan(&others).Error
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
			_ = s.DB.Exec("update users set status=? where username=?", st, u).Error
			_ = s.DB.Exec("delete from sessions where username=?", u).Error
		case "revoke_sessions":
			_ = s.DB.Exec("delete from sessions where username=?", u).Error
		case "add_group":
			if err := s.DB.Exec("insert into account_group_members(group_id, username) values(?,?) on conflict do nothing", in.GroupID, u).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "remove_group":
			_ = s.DB.Exec("delete from account_group_members where group_id=? and username=?", in.GroupID, u).Error
		case "assign_role":
			if err := s.DB.Exec("insert into user_roles(username, role_id, scope_type, scope_id) values(?,?,?,?) on conflict do nothing",
				u, in.RoleID, in.ScopeType, in.ScopeID).Error; err != nil {
				res.OK, res.Message = false, err.Error()
			}
		case "remove_role":
			_ = s.DB.Exec("delete from user_roles where username=? and role_id=?", u, in.RoleID).Error
		default:
			res.OK, res.Message = false, "unknown action"
		}
		outcomes = append(outcomes, res)
	}
	s.RecordAudit(actor, 0, fmt.Sprintf("iam.accounts.bulk %s count=%d", in.Action, len(in.Usernames)), "", "ok", "")
	s.Changes.Notify()
	return c.JSON(outcomes)
}
