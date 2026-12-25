package network

import (
	"github.com/gofiber/fiber/v3"
	"noduno/internal/api/core"
)

type Handler struct{ *core.Env }

func (s *Handler) RegisterRoutes(app fiber.Router) {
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
}
