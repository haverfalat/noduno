package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
)

func allPermissionIDs() []string {
	return permissions.AllIDs()
}

func validPermission(id string) bool {
	return permissions.Valid(id)
}

func seedSystemRoles(db *gorm.DB) {
	for _, r := range permissions.DefaultSystemRoles() {
		raw, _ := json.Marshal(r.Permissions)
		_ = db.Exec(`insert into roles(name, description, system, permissions)
			values(?, ?, true, ?::jsonb) on conflict(name) do nothing`, r.Name, r.Description, string(raw)).Error
	}
}

func scopeMatches(assignedType, assignedID, targetType, targetID, targetDeviceTeam string) bool {
	if assignedType == "" || assignedType == "global" {
		return true
	}
	if targetType == "" || targetType == "global" {
		return assignedType == "global"
	}
	if targetType == "device" && assignedType == "device_group" {
		return assignedID == "" || (targetDeviceTeam != "" && assignedID == targetDeviceTeam)
	}
	return assignedType == targetType && (assignedID == "" || assignedID == targetID)
}

func inTimeWindowUTC(window string, now time.Time) bool {
	window = strings.TrimSpace(window)
	if window == "" {
		return true
	}
	parts := strings.Split(window, "-")
	if len(parts) != 2 {
		return true
	}
	cur := now.UTC().Format("15:04")
	start, end := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if start <= end {
		return cur >= start && cur <= end
	}
	return cur >= start || cur <= end
}

// collectUserGroups resolves direct and nested parent account groups with cycle detection.
func (s server) collectUserGroups(username string) ([]int64, map[int64]string) {
	type gRow struct {
		ID       int64
		Name     string
		ParentID *int64
	}
	var all []gRow
	_ = s.db.Raw("select id, name, parent_id from account_groups").Scan(&all).Error
	byID := map[int64]gRow{}
	for _, g := range all {
		byID[g.ID] = g
	}
	var direct []int64
	_ = s.db.Raw("select group_id from account_group_members where username=?", username).Scan(&direct).Error

	visited := map[int64]bool{}
	names := map[int64]string{}
	var out []int64
	queue := append([]int64(nil), direct...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if visited[id] {
			continue
		}
		visited[id] = true
		g, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, id)
		names[id] = g.Name
		if g.ParentID != nil && !visited[*g.ParentID] {
			queue = append(queue, *g.ParentID)
		}
	}
	return out, names
}

// canOperateScope reports whether username holds any operational/control
// permission (via Admin, Roles, Account Groups, Direct Overrides, Policies, or
// Device Group operator membership) on the given scope ("device" or "device_group").
func (s server) canOperateScope(username, scopeType, scopeID string) bool {
	for _, perm := range []string{
		permissions.PermDevicesManage,
		permissions.PermDevicesPower,
		permissions.PermRemoteScreen,
		permissions.PermRemoteDesktopControl,
		permissions.PermRemoteCamera,
		permissions.PermRemoteAudio,
		permissions.PermTerminalExecute,
		permissions.PermFilesUpload,
		permissions.PermFilesDelete,
		permissions.PermProcessesTerminate,
		permissions.PermServicesManage,
		permissions.PermRegistryEdit,
		permissions.PermNetworkForward,
		permissions.PermNetworkRoutes,
		permissions.PermNotificationsSend,
		permissions.PermOperationsBulk,
	} {
		if s.evaluatePermission(username, perm, scopeType, scopeID).Allowed {
			return true
		}
	}
	return false
}

// evaluatePermission is the centralized RBAC + ABAC + Scoped Policy permission evaluator.
func (s server) evaluatePermission(username, perm, scopeType, scopeID string) protocol.EffectiveDecision {
	dec := protocol.EffectiveDecision{Permission: perm, ScopeType: scopeType, ScopeID: scopeID}
	if scopeType == "" {
		dec.ScopeType = "global"
	}

	var u struct {
		Admin   bool
		Status  string
		Expired bool
	}
	err := s.db.Raw(`select admin, coalesce(status,'active') as status,
		(expires_at is not null and expires_at <= now()) as expired
		from users where username=?`, username).Scan(&u).Error
	if err != nil || u.Status == "" {
		dec.Reason = "Account not found"
		return dec
	}
	if u.Status != "active" || u.Expired {
		dec.Restrictions = append(dec.Restrictions, "Account status: "+u.Status)
		dec.Reason = "Denied: account is " + u.Status
		return dec
	}

	if u.Admin {
		dec.Allowed = true
		dec.Sources = append(dec.Sources, "Built-in Administrator")
		dec.Reason = "Allowed via built-in Administrator privilege"
		return dec
	}

	deviceTeam := ""
	if dec.ScopeType == "device" && dec.ScopeID != "" {
		_ = s.db.Raw("select team from devices where id=?", dec.ScopeID).Scan(&deviceTeam).Error
	}

	// 1. Direct user permissions (allow/deny).
	var directPerms []struct {
		Effect, ScopeType, ScopeID string
	}
	_ = s.db.Raw(`select effect, scope_type, scope_id from user_permissions where username=? and (permission=? or permission='*')`,
		username, perm).Scan(&directPerms).Error
	for _, dp := range directPerms {
		if !scopeMatches(dp.ScopeType, dp.ScopeID, dec.ScopeType, dec.ScopeID, deviceTeam) {
			continue
		}
		if dp.Effect == "deny" {
			dec.Restrictions = append(dec.Restrictions, fmt.Sprintf("Direct deny override (%s:%s)", dp.ScopeType, dp.ScopeID))
		} else {
			dec.Sources = append(dec.Sources, fmt.Sprintf("Direct grant (%s:%s)", dp.ScopeType, dp.ScopeID))
		}
	}

	// 2. Direct user roles.
	type roleGrant struct {
		RoleID      int64
		RoleName    string
		ScopeType   string
		ScopeID     string
		Permissions string
		Origin      string
	}
	var grants []roleGrant
	_ = s.db.Raw(`select r.id as role_id, r.name as role_name, ur.scope_type, ur.scope_id, r.permissions::text as permissions, 'Direct role' as origin
		from user_roles ur join roles r on r.id=ur.role_id where ur.username=?`, username).Scan(&grants).Error

	// 3. Account group roles (including nested parent groups).
	groupIDs, groupNames := s.collectUserGroups(username)
	if len(groupIDs) > 0 {
		var gGrants []struct {
			GroupID     int64
			RoleID      int64
			RoleName    string
			ScopeType   string
			ScopeID     string
			Permissions string
		}
		_ = s.db.Raw(`select gr.group_id, r.id as role_id, r.name as role_name, gr.scope_type, gr.scope_id, r.permissions::text as permissions
			from group_roles gr join roles r on r.id=gr.role_id where gr.group_id in ?`, groupIDs).Scan(&gGrants).Error
		for _, gg := range gGrants {
			grants = append(grants, roleGrant{
				RoleID: gg.RoleID, RoleName: gg.RoleName, ScopeType: gg.ScopeType, ScopeID: gg.ScopeID,
				Permissions: gg.Permissions, Origin: "Group: " + groupNames[gg.GroupID],
			})
		}
	}

	roleIDs := map[int64]bool{}
	for _, g := range grants {
		roleIDs[g.RoleID] = true
		if !scopeMatches(g.ScopeType, g.ScopeID, dec.ScopeType, dec.ScopeID, deviceTeam) {
			continue
		}
		var perms []string
		if json.Unmarshal([]byte(g.Permissions), &perms) == nil && (slices.Contains(perms, perm) || slices.Contains(perms, "*")) {
			dec.Sources = append(dec.Sources, fmt.Sprintf("%s -> Role: %s (%s)", g.Origin, g.RoleName, g.ScopeType))
		}
	}

	// 4. Device-group memberships (viewer/operator grants).
	var legacy []struct{ Team, Role string }
	_ = s.db.Raw("select team, role from memberships where username=?", username).Scan(&legacy).Error
	isOperatorPerm := func(p string) bool {
		if p == "devices.revoke" {
			return false
		}
		return p == "groups.view" || p == "notifications.send" || p == "operations.bulk" || p == "hardware.manage" ||
			strings.HasPrefix(p, "devices.") || strings.HasPrefix(p, "remote.") || strings.HasPrefix(p, "remote_desktop.") ||
			strings.HasPrefix(p, "clipboard.") || strings.HasPrefix(p, "location.") || strings.HasPrefix(p, "terminal.") ||
			strings.HasPrefix(p, "network.") || strings.HasPrefix(p, "files.") || strings.HasPrefix(p, "processes.") ||
			strings.HasPrefix(p, "services.") || strings.HasPrefix(p, "registry.") || strings.HasPrefix(p, "monitoring.")
	}
	isViewerPerm := func(p string) bool {
		switch p {
		case "groups.view", "devices.view", "remote_desktop.view", "clipboard.view", "location.view",
			"files.view", "processes.view", "services.view", "registry.view", "monitoring.view":
			return true
		default:
			return false
		}
	}
	for _, m := range legacy {
		if dec.ScopeType == "device_group" && dec.ScopeID != "" && dec.ScopeID != m.Team {
			continue
		}
		if dec.ScopeType == "device" && dec.ScopeID != "" && deviceTeam != m.Team {
			continue
		}
		if m.Role == "operator" && isOperatorPerm(perm) {
			dec.Sources = append(dec.Sources, fmt.Sprintf("Device Group %q (operator)", m.Team))
		} else if m.Role == "viewer" && isViewerPerm(perm) {
			dec.Sources = append(dec.Sources, fmt.Sprintf("Device Group %q (viewer)", m.Team))
		}
	}

	// 5. Scoped & Conditional Policies (user, group, role bindings).
	var polRows []struct {
		ID          int64
		Name        string
		Effect      string
		Permissions string
		ScopeType   string
		ScopeID     string
		Conditions  string
	}
	_ = s.db.Raw(`select distinct p.id, p.name, p.effect, p.permissions::text as permissions, p.scope_type, p.scope_id, p.conditions::text as conditions
		from policies p join policy_bindings pb on pb.policy_id=p.id
		where p.enabled=true and (
			(pb.subject_type='user' and pb.subject_id=?)
			or (pb.subject_type='group' and pb.subject_id in ?)
			or (pb.subject_type='role' and pb.subject_id in ?)
		)`, username, int64Strings(groupIDs), mapKeyStrings(roleIDs)).Scan(&polRows).Error

	now := time.Now()
	for _, pol := range polRows {
		var perms []string
		if json.Unmarshal([]byte(pol.Permissions), &perms) != nil || (!slices.Contains(perms, perm) && !slices.Contains(perms, "*")) {
			continue
		}
		if !scopeMatches(pol.ScopeType, pol.ScopeID, dec.ScopeType, dec.ScopeID, deviceTeam) {
			continue
		}
		var cond protocol.PolicyCondition
		_ = json.Unmarshal([]byte(pol.Conditions), &cond)
		if cond.DeviceGroup != "" && dec.ScopeType == "device_group" && dec.ScopeID != cond.DeviceGroup {
			continue
		}
		if cond.TimeWindow != "" && !inTimeWindowUTC(cond.TimeWindow, now) {
			if pol.Effect == "allow" {
				dec.Restrictions = append(dec.Restrictions, fmt.Sprintf("Policy %q outside allowed time window (%s UTC)", pol.Name, cond.TimeWindow))
			}
			continue
		}
		if pol.Effect == "deny" {
			dec.Restrictions = append(dec.Restrictions, fmt.Sprintf("Deny policy: %s", pol.Name))
		} else {
			dec.Sources = append(dec.Sources, fmt.Sprintf("Allow policy: %s", pol.Name))
		}
	}

	// Precedence: Explicit Deny always overrides Allow; Deny by default.
	if len(dec.Restrictions) > 0 {
		dec.Allowed = false
		dec.Reason = "Denied by explicit restriction: " + dec.Restrictions[0]
		return dec
	}
	if len(dec.Sources) > 0 {
		dec.Allowed = true
		dec.Reason = "Allowed via " + dec.Sources[0]
		return dec
	}
	dec.Allowed = false
	dec.Reason = "Denied by default (no matching grant)"
	return dec
}

func int64Strings(ids []int64) []string {
	if len(ids) == 0 {
		return []string{"__none__"}
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.FormatInt(id, 10)
	}
	return out
}

func mapKeyStrings(m map[int64]bool) []string {
	if len(m) == 0 {
		return []string{"__none__"}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, strconv.FormatInt(k, 10))
	}
	return out
}
