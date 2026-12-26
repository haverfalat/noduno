package profiles

import (
	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
)

type Handler struct{ *core.Env }

func (s *Handler) RegisterAgentRoutes(app *fiber.App) {
	app.Get("/agent/config", s.agentConfig)
	app.Post("/agent/config/ack", s.agentConfigAck)
	app.Post("/agent/activity/apps", s.ingestApps)
	app.Post("/agent/activity/disk", s.ingestDisk)
	app.Post("/agent/activity/screenshots", s.ingestScreenshot)
}

func (s *Handler) RegisterAdminRoutes(app *fiber.App) {
	app.Get("/profiles", s.listProfiles)
	app.Get("/groups/:name/profiles", s.listGroupProfiles)
	app.Post("/groups/:name/profiles", s.createProfile)
	app.Get("/profiles/:id", s.getProfile)
	app.Put("/profiles/:id", s.updateProfile)
	app.Delete("/profiles/:id", s.deleteProfile)
	app.Post("/profiles/:id/apply", s.applyProfile)

	app.Get("/devices/:id/config", s.getDeviceConfig)
	app.Put("/devices/:id/config", s.updateDeviceConfig)
	app.Post("/devices/:id/config/apply-profile", s.applyDeviceProfile)

	app.Get("/devices/:id/activity/apps", s.listAppActivity)
	app.Get("/devices/:id/activity/disk", s.listDiskActivity)
	app.Get("/devices/:id/activity/screenshots", s.listScreenshots)
	app.Get("/devices/:id/activity/screenshots/:shotId/image", s.screenshotImage)
	app.Delete("/devices/:id/activity/screenshots/:shotId", s.deleteScreenshot)
	app.Get("/devices/:id/activity/timeline", s.activityTimeline)
}
