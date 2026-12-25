package iam

import (
	"github.com/gofiber/fiber/v3"
	"noduno/internal/api/core"
)

type Handler struct{ *core.Env }

func (s *Handler) RegisterRoutes(app fiber.Router) {
	app.Get("/iam/permissions", s.listPermissions)
	app.Get("/iam/accounts", s.RequirePerm("accounts.view"), s.listIAMAccounts)
	app.Put("/iam/accounts/:username", s.RequirePerm("accounts.edit"), s.updateIAMAccount)
	app.Post("/iam/accounts/:username/revoke-sessions", s.RequirePerm("accounts.edit"), s.revokeAccountSessions)
	app.Get("/iam/accounts/:username/effective", s.RequirePerm("accounts.view"), s.accountEffective)
	app.Post("/iam/accounts/:username/roles", s.RequirePerm("accounts.manage_permissions"), s.assignUserRole)
	app.Delete("/iam/accounts/:username/roles", s.RequirePerm("accounts.manage_permissions"), s.removeUserRole)
	app.Post("/iam/accounts/:username/permissions", s.RequirePerm("accounts.manage_permissions"), s.setDirectPermission)
	app.Delete("/iam/accounts/:username/permissions", s.RequirePerm("accounts.manage_permissions"), s.removeDirectPermission)
	app.Post("/iam/accounts/bulk", s.RequirePerm("accounts.edit"), s.bulkAccounts)
	app.Get("/iam/groups", s.RequirePerm("groups.view"), s.listAccountGroups)
	app.Post("/iam/groups", s.RequirePerm("groups.manage"), s.saveAccountGroup)
	app.Delete("/iam/groups/:id", s.RequirePerm("groups.manage"), s.deleteAccountGroup)
	app.Post("/iam/groups/:id/members", s.RequirePerm("groups.manage"), s.addGroupMember)
	app.Delete("/iam/groups/:id/members/:username", s.RequirePerm("groups.manage"), s.removeGroupMember)
	app.Post("/iam/groups/:id/roles", s.RequirePerm("accounts.manage_permissions"), s.assignGroupRole)
	app.Get("/iam/roles", s.RequirePerm("roles.view"), s.listRoles)
	app.Post("/iam/roles", s.RequirePerm("roles.manage"), s.saveRole)
	app.Delete("/iam/roles/:id", s.RequirePerm("roles.manage"), s.deleteRole)
	app.Get("/iam/policies", s.RequirePerm("roles.view"), s.listPolicies)
	app.Post("/iam/policies", s.RequirePerm("policies.manage"), s.savePolicy)
	app.Delete("/iam/policies/:id", s.RequirePerm("policies.manage"), s.deletePolicy)
	app.Post("/iam/simulate", s.RequirePerm("accounts.view"), s.simulatePermission)
}
