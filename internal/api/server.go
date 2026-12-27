package api

import (
	_ "embed"
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"gorm.io/gorm"

	"noduno/internal/api/audit"
	"noduno/internal/api/auth"
	"noduno/internal/api/core"
	"noduno/internal/api/devices"
	"noduno/internal/api/export"
	"noduno/internal/api/iam"
	"noduno/internal/api/network"
	"noduno/internal/api/profiles"
	"noduno/internal/api/realtime"
	"noduno/internal/api/releases"
	"noduno/internal/api/scheduler"
	"noduno/internal/api/sessions"
	"noduno/pkg/core/actions"
	"noduno/pkg/core/capabilities"
	apperrors "noduno/pkg/core/errors"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

//go:embed schema.sql
var Schema string

func CreateUser(db *gorm.DB, in protocol.Login, admin bool) error {
	return auth.CreateUser(db, in, admin)
}

type server struct{ *core.Env }

func New(db *gorm.DB) *fiber.App {
	return NewWithWebAdmin(db, "")
}

func NewWithWebAdmin(db *gorm.DB, webDir string) *fiber.App {
	core.SeedSystemRoles(db)

	env := &core.Env{
		DB:       db,
		Hub:      realtime.NewHub(),
		Changes:  realtime.NewChanges(),
		Presence: realtime.NewPresence(),
	}
	s := server{
		Env: env,
	}
	sessH := sessions.New(env)
	env.CloseDeviceSessions = sessH.CloseDeviceSessions

	authH := &auth.Handler{Env: env}
	auditH := &audit.Handler{Env: env}
	devH := &devices.Handler{Env: env}
	expH := &export.Handler{Env: env}
	iamH := &iam.Handler{Env: env}
	netH := &network.Handler{Env: env}
	profH := &profiles.Handler{Env: env}
	relH := &releases.Handler{Env: env}
	schedH := &scheduler.Handler{Env: env}

	schedH.Start()
	relH.StartGitHubSync()

	app := fiber.New(fiber.Config{
		ErrorHandler: handleError,
		BodyLimit:    128 << 20,
		TrustProxy:   true,
		TrustProxyConfig: fiber.TrustProxyConfig{
			Loopback:   true,
			Private:    true,
			LinkLocal:  true,
			UnixSocket: true,
		},
		ProxyHeader: fiber.HeaderXForwardedFor,
	})
	app.Use(func(c fiber.Ctx) error {
		// If a trusted reverse proxy sets CF-Connecting-IP or X-Real-IP without X-Forwarded-For,
		// promote it so c.IP() resolves the real external client IP consistently everywhere.
		if c.IsProxyTrusted() {
			if cf := c.Get("CF-Connecting-IP"); cf != "" {
				c.Request().Header.Set(fiber.HeaderXForwardedFor, cf)
			} else if c.Get(fiber.HeaderXForwardedFor) == "" {
				if realIP := c.Get("X-Real-IP"); realIP != "" {
					c.Request().Header.Set(fiber.HeaderXForwardedFor, realIP)
				}
			}
		}
		c.Set("Cache-Control", "no-store")
		if origin := c.Get("Origin"); isDesktopOrigin(origin) {
			c.Set("Access-Control-Allow-Origin", origin)
			c.Set("Access-Control-Allow-Credentials", "true")
			c.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			c.Set("Access-Control-Expose-Headers", "X-Noduno-Web-Key")
			c.Set("Vary", "Origin")
			if c.Method() == fiber.MethodOptions {
				return c.SendStatus(fiber.StatusNoContent)
			}
		}
		return c.Next()
	})

	app.Post("/login", limiter.New(limiter.Config{Max: 10, Expiration: 5 * time.Second}), authH.Login)
	app.Post("/deploy", env.NotifyAfter(authH.Deploy))
	app.Post("/enroll", env.NotifyAfter(authH.Enroll))
	app.Post("/heartbeat", authH.Heartbeat)
	app.Get("/presence", s.presenceSocket)
	app.Get("/sessions/next", sessH.Next)
	app.Get("/agent/sessions/:session", sessH.AgentSocket)
	app.Post("/agent/machine", env.NotifyAfter(authH.Machine))
	app.Get("/agent/update/:os/:arch", relH.UpdateManifest)
	app.Get("/agent/release/:os/:arch", relH.ReleaseBinary)
	app.Get("/admin/update/:os/:arch", relH.AdminUpdateManifest)
	app.Get("/admin/release/:os/:arch", relH.AdminReleaseBinary)
	app.Get("/admin/installer/:os/:arch", relH.AdminReleaseBinary)
	app.Get("/:groupid/p/:profileid/:platform<regex(^(darwin|mac|macos|linux|windows|win|android|apk)$)>/:arch<regex(^(amd64|arm64|x64|x86_64|aarch64)$)>", relH.PublicProfileBinary)
	app.Get("/:groupid/:platform<regex(^(darwin|mac|macos|linux|windows|win|android|apk)$)>/:arch<regex(^(amd64|arm64|x64|x86_64|aarch64)$)>", relH.PublicGroupBinary)
	app.Get("/:groupid/:platform<regex(^(android|apk)$)>", relH.PublicGroupBinary)
	app.Post("/report", devH.Report)
	auditH.RegisterAgentRoutes(app)
	profH.RegisterAgentRoutes(app)
	app.Get("/audio/changes", s.audioChanges)

	sessH.RegisterWebAdmin(app, webDir)

	app.Use(env.Authenticate)
	app.Use(auditH.Middleware)
	auditH.RegisterAdminRoutes(app)
	app.Post("/me/password", authH.ChangeOwnPassword)
	app.Post("/logout", authH.Logout)
	app.Get("/inventory", devH.Inventory)
	app.Get("/inventory/changes", s.inventoryChanges)
	app.Post("/invite", authH.Invite)
	app.Post("/devices/:id/sessions", sessH.Create)
	app.Get("/sessions/:session", sessH.AdminSocket)
	app.Get("/groups/:name/agent/:os/:arch", relH.GroupBinary)
	app.Get("/groups/:name/profiles/:profileId/agent/:os/:arch", relH.ProfileBinary)
	app.Delete("/devices/:id", env.NotifyAfter(devH.Remove))
	app.Put("/devices/:id/notes", devH.UpdateNotes)
	app.Get("/actions", s.listActions)
	app.Get("/capabilities", s.listCapabilities)
	app.Get("/transport/stats", s.transportStats)
	app.Get("/releases", relH.ListReleases)
	app.Get("/presets", devH.ListPresets)
	app.Post("/presets", devH.SavePreset)
	app.Delete("/presets/:id", devH.DeletePreset)
	iamH.RegisterRoutes(app)
	profH.RegisterAdminRoutes(app)
	schedH.RegisterRoutes(app)
	app.Post("/export", expH.RunExport)
	app.Post("/devices/:id/audio", devH.AudioSetting)
	netH.RegisterRoutes(app)

	app.Use(func(c fiber.Ctx) error {
		if !core.Current(c).Admin {
			return fiber.ErrForbidden
		}
		return c.Next()
	})
	app.Put("/releases/:os/:arch", relH.PublishRelease)
	app.Post("/releases/sync", relH.TriggerGitHubSync)
	app.Get("/releases/sync/status", relH.GitHubSyncStatus)
	app.Post("/users", env.NotifyAfter(authH.CreateUserRoute))
	app.Post("/users/:username/password", authH.ResetUserPassword)
	app.Post("/groups", env.NotifyAfter(authH.CreateGroup))
	app.Post("/access", env.NotifyAfter(authH.GrantAccess))
	return app
}

func (s server) presenceSocket(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	ip := c.IP()
	var upgrade websocket.FastHTTPUpgrader
	return upgrade.Upgrade(c.RequestCtx(), func(conn *websocket.Conn) {
		defer conn.Close()
		conn.SetReadLimit(1)
		connectedAt := time.Now()
		var ver string
		_ = s.DB.Raw("select coalesce(version,'') from devices where id=?", id).Scan(&ver).Error
		_ = s.DB.Exec("insert into connection_events(device,event,version,ip) values(?,?,?,?)", id, "connected", ver, ip).Error
		s.Presence.Replace(id, conn)
		s.Changes.Notify()
		defer func() {
			s.Presence.ClearIfMatch(id, conn)
			dur := int64(time.Since(connectedAt).Seconds())
			_ = s.DB.Exec("insert into connection_events(device,event,duration_s,version,ip) values(?,?,?,?,?)", id, "disconnected", dur, ver, ip).Error
			s.Changes.Notify()
		}()
		for {
			conn.SetReadDeadline(time.Now().Add(20 * time.Second))
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage || len(data) != 0 {
				return
			}
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if conn.WriteMessage(websocket.BinaryMessage, nil) != nil {
				return
			}
		}
	})
}

func (s server) inventoryChanges(c fiber.Ctx) error {
	since, _ := strconv.ParseUint(c.Query("since"), 10, 64)
	version, ready := s.Changes.Snapshot()
	if since == version {
		select {
		case <-ready:
			version = s.Changes.Version()
		case <-time.After(8 * time.Second):
		}
	}
	return c.JSON(version)
}

func (s server) audioChanges(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	ready, cleanup := s.Changes.RegisterAudio(id)
	defer cleanup()
	var pending bool
	if err := s.DB.Raw("select exists(select 1 from audio_settings where device=? and expires>now())", id).Scan(&pending).Error; err != nil {
		return err
	}
	if !pending {
		select {
		case <-ready:
			pending = true
		case <-time.After(7 * time.Second):
		}
	}
	return c.JSON(pending)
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

func isDesktopOrigin(origin string) bool {
	return origin == "http://tauri.localhost" ||
		origin == "https://tauri.localhost" ||
		origin == "tauri://localhost" ||
		origin == "http://localhost:5173" ||
		origin == "http://127.0.0.1:5173"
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
