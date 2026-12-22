package api

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"gorm.io/gorm"
	"noduno/internal/actions"
	"noduno/internal/capabilities"
	apperrors "noduno/internal/errors"
	"noduno/internal/transport"
)

//go:embed schema.sql
var Schema string

type server struct {
	db       *gorm.DB
	hub      *hub
	changes  *changes
	presence *presence
	sessions *sessions
}

func New(db *gorm.DB) *fiber.App {
	return NewWithWebAdmin(db, "")
}

func NewWithWebAdmin(db *gorm.DB, webDir string) *fiber.App {
	seedSystemRoles(db)
	s := server{sessions: &sessions{items: make(map[string]*remoteSession)}, db: db, changes: newChanges(), presence: &presence{live: make(map[int64]*websocket.Conn)}}
	s.startScheduler()
	s.startGitHubSync()
	app := fiber.New(fiber.Config{ErrorHandler: handleError, BodyLimit: 128 << 20})
	app.Use(func(c fiber.Ctx) error { c.Set("Cache-Control", "no-store"); return c.Next() })

	app.Post("/login", limiter.New(limiter.Config{Max: 10, Expiration: 5 * time.Second}), s.login)
	app.Post("/deploy", s.notifyAfter(s.deploy))
	app.Post("/enroll", s.notifyAfter(s.enroll))
	app.Post("/heartbeat", s.heartbeat)
	app.Get("/presence", s.presenceSocket)
	app.Get("/sessions/next", s.nextSession)
	app.Get("/agent/sessions/:session", s.agentSession)
	app.Post("/agent/machine", s.notifyAfter(s.machine))
	app.Get("/agent/update/:os/:arch", s.updateManifest)
	app.Get("/agent/release/:os/:arch", s.releaseBinary)
	app.Get("/admin/update/:os/:arch", s.adminUpdateManifest)
	app.Get("/admin/release/:os/:arch", s.adminReleaseBinary)
	app.Get("/admin/installer/:os/:arch", s.adminReleaseBinary)
	app.Get("/:groupid/:platform<regex(^(darwin|mac|macos|linux|windows|win|android|apk)$)>/:arch<regex(^(amd64|arm64|x64|x86_64|aarch64)$)>", s.publicGroupBinary)
	app.Get("/:groupid/:platform<regex(^(android|apk)$)>", s.publicGroupBinary)
	app.Post("/report", s.report)
	app.Post("/agent/events", s.agentEvents)
	app.Post("/agent/decommission", s.notifyAfter(s.agentDecommission))
	app.Get("/audio/changes", s.audioChanges)

	if webDir != "" {
		s.registerWebAdmin(app, webDir)
	}

	// Administrator plane.
	app.Use(s.authenticate)
	app.Use(s.auditMiddleware)
	app.Post("/audit/ui", s.uiAuditEvent)
	app.Post("/me/password", s.changeOwnPassword)
	app.Post("/logout", s.logout)
	app.Get("/inventory", s.inventory)
	app.Get("/inventory/changes", s.inventoryChanges)
	app.Post("/invite", s.invite)
	app.Post("/devices/:id/sessions", s.createSession)
	app.Get("/sessions/:session", s.adminSession)
	app.Get("/groups/:name/agent/:os/:arch", s.groupBinary)
	app.Delete("/devices/:id", s.notifyAfter(s.remove))
	app.Post("/devices/:id/revoke", s.notifyAfter(s.revokeDevice))
	app.Get("/devices/:id/history", s.deviceHistory)
	app.Get("/audit", s.listAudit)
	app.Get("/actions", s.listActions)
	app.Get("/capabilities", s.listCapabilities)
	app.Get("/transport/stats", s.transportStats)
	app.Get("/releases", s.listReleases)
	app.Get("/presets", s.listPresets)
	app.Post("/presets", s.savePreset)
	app.Delete("/presets/:id", s.deletePreset)
	app.Get("/iam/permissions", s.listPermissions)
	app.Get("/iam/accounts", s.requirePerm("accounts.view"), s.listIAMAccounts)
	app.Put("/iam/accounts/:username", s.requirePerm("accounts.edit"), s.updateIAMAccount)
	app.Post("/iam/accounts/:username/revoke-sessions", s.requirePerm("accounts.edit"), s.revokeAccountSessions)
	app.Get("/iam/accounts/:username/effective", s.requirePerm("accounts.view"), s.accountEffective)
	app.Post("/iam/accounts/:username/roles", s.requirePerm("accounts.manage_permissions"), s.assignUserRole)
	app.Delete("/iam/accounts/:username/roles", s.requirePerm("accounts.manage_permissions"), s.removeUserRole)
	app.Post("/iam/accounts/:username/permissions", s.requirePerm("accounts.manage_permissions"), s.setDirectPermission)
	app.Delete("/iam/accounts/:username/permissions", s.requirePerm("accounts.manage_permissions"), s.removeDirectPermission)
	app.Post("/iam/accounts/bulk", s.requirePerm("accounts.edit"), s.bulkAccounts)
	app.Get("/iam/groups", s.requirePerm("groups.view"), s.listAccountGroups)
	app.Post("/iam/groups", s.requirePerm("groups.manage"), s.saveAccountGroup)
	app.Delete("/iam/groups/:id", s.requirePerm("groups.manage"), s.deleteAccountGroup)
	app.Post("/iam/groups/:id/members", s.requirePerm("groups.manage"), s.addGroupMember)
	app.Delete("/iam/groups/:id/members/:username", s.requirePerm("groups.manage"), s.removeGroupMember)
	app.Post("/iam/groups/:id/roles", s.requirePerm("accounts.manage_permissions"), s.assignGroupRole)
	app.Get("/iam/roles", s.requirePerm("roles.view"), s.listRoles)
	app.Post("/iam/roles", s.requirePerm("roles.manage"), s.saveRole)
	app.Delete("/iam/roles/:id", s.requirePerm("roles.manage"), s.deleteRole)
	app.Get("/iam/policies", s.requirePerm("roles.view"), s.listPolicies)
	app.Post("/iam/policies", s.requirePerm("policies.manage"), s.savePolicy)
	app.Delete("/iam/policies/:id", s.requirePerm("policies.manage"), s.deletePolicy)
	app.Post("/iam/simulate", s.requirePerm("accounts.view"), s.simulatePermission)
	app.Get("/schedules", s.listSchedules)
	app.Post("/schedules", s.requirePerm("operations.bulk"), s.saveSchedule)
	app.Delete("/schedules/:id", s.requirePerm("operations.bulk"), s.deleteSchedule)
	app.Post("/schedules/:id/pause", s.requirePerm("operations.bulk"), s.setScheduleStatus("paused"))
	app.Post("/schedules/:id/resume", s.requirePerm("operations.bulk"), s.setScheduleStatus("active"))
	app.Post("/schedules/:id/run-now", s.requirePerm("operations.bulk"), s.runScheduleNow)
	app.Get("/schedules/runs", s.listScheduleRuns)
	app.Post("/export", s.runExport)
	app.Post("/devices/:id/audio", s.audioSetting)
	app.Get("/devices/:id/port-forwards", s.listPortForwardRules)
	app.Post("/devices/:id/port-forwards", s.savePortForwardRule)
	app.Delete("/devices/:id/port-forwards/:ruleId", s.deletePortForwardRule)
	app.Get("/devices/:id/vpn-routes", s.listVPNRouteRules)
	app.Post("/devices/:id/vpn-routes", s.saveVPNRouteRule)
	app.Delete("/devices/:id/vpn-routes/:ruleId", s.deleteVPNRouteRule)
	app.Get("/vpn-routes/active", s.listActiveVPNRoutes)
	app.Get("/devices/:id/peripherals/claims", s.listPeripheralClaims)
	app.Post("/devices/:id/peripherals/claim", s.claimPeripheral)
	app.Delete("/devices/:id/peripherals/claims/:claimId", s.releasePeripheralClaim)

	app.Use(func(c fiber.Ctx) error {
		if !current(c).Admin {
			return fiber.ErrForbidden
		}
		return c.Next()
	})
	app.Put("/releases/:os/:arch", s.publishRelease)
	app.Post("/releases/sync", s.triggerGitHubSync)
	app.Get("/releases/sync/status", s.githubSyncStatus)
	app.Post("/users", s.notifyAfter(s.user))
	app.Post("/users/:username/password", s.resetUserPassword)
	app.Post("/groups", s.notifyAfter(s.group))
	app.Post("/access", s.notifyAfter(s.access))
	return app
}

func read(c fiber.Ctx, v any) bool {
	d := json.NewDecoder(bytes.NewReader(c.BodyRaw()))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func (s server) listActions(c fiber.Ctx) error {
	if c.Query("scheduleable") == "true" {
		return c.JSON(actions.Scheduleable())
	}
	if c.Query("bulk") == "true" {
		return c.JSON(actions.BulkEligible())
	}
	return c.JSON(actions.Catalog())
}

func (s server) listCapabilities(c fiber.Ctx) error {
	return c.JSON(capabilities.Catalog())
}

func (s server) transportStats(c fiber.Ctx) error {
	return c.JSON(transport.Global.Snapshot())
}

func handleError(c fiber.Ctx, err error) error {
	var ae *apperrors.AppError
	var e *fiber.Error
	switch {
	case errors.As(err, &ae):
		return c.Status(ae.HTTPStatus()).SendString(ae.Message)
	case errors.As(err, &e):
		return fiber.DefaultErrorHandler(c, e)
	case errors.Is(err, gorm.ErrDuplicatedKey), errors.Is(err, gorm.ErrForeignKeyViolated):
		return c.Status(409).SendString("A record already exists or a required record is missing")
	default:
		log.Print(err)
		return fiber.DefaultErrorHandler(c, fiber.ErrInternalServerError)
	}
}
