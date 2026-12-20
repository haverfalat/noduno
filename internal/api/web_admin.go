package api

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"noduno/internal/transport"
)

const (
	webSessionCookie = "noduno-web-join"
	webSessionDigest = "noduno-web-login-digest"
	webSessionPath   = "/web/sessions/"
	webJoinLifetime  = 30 * time.Second
)

//go:embed mobile.html
var mobileUIHTML []byte

func (s server) registerWebAdmin(app *fiber.App, dir string) {
	serveMobile := func(c fiber.Ctx) error {
		c.Set("Cache-Control", "no-store")
		c.Set("Content-Type", "text/html; charset=utf-8")
		return c.Send(mobileUIHTML)
	}
	app.Get("/m", serveMobile)
	app.Get("/m/", serveMobile)
	app.Get("/web", func(c fiber.Ctx) error {
		c.Set("Cache-Control", "no-store")
		return c.SendFile(filepath.Join(dir, "index.html"))
	})
	for _, name := range []string{"boot.js", "wasm_exec.js", "noduno.wasm", "icon.png", "manifest.json", "version.json"} {
		fileName := name
		app.Get("/web/"+fileName, func(c fiber.Ctx) error {
			if fileName == "version.json" {
				c.Set("Cache-Control", "no-store")
			}
			return c.SendFile(filepath.Join(dir, fileName))
		})
	}
	app.Post("/web/devices/:id/sessions", requireWebOrigin, s.authenticate, func(c fiber.Ctx) error {
		return s.createRemoteSession(c, true)
	})
	app.Get(webSessionPath+":session", requireWebOrigin, s.authenticateWebJoin, s.authenticate, s.adminSession)
}

func requireWebOrigin(c fiber.Ctx) error {
	origin, err := url.Parse(c.Get("Origin"))
	if err != nil || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" ||
		origin.Fragment != "" || origin.User != nil ||
		!strings.EqualFold(origin.Host, string(c.Request().Header.Host())) {
		return fiber.ErrForbidden
	}
	// Some browsers omit Fetch Metadata from WebSocket handshakes.
	if site := c.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return fiber.ErrForbidden
	}
	if host := origin.Hostname(); origin.Scheme != "https" &&
		!(origin.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")) {
		return fiber.ErrForbidden
	}
	return c.Next()
}

func setWebSessionCookie(c fiber.Ctx, session *remoteSession) {
	key := rand.Text()
	session.webKey = digest(key)
	session.webLoginDigest = bearer(c)
	c.Cookie(&fiber.Cookie{
		Name: webSessionCookie, Value: key, Path: webSessionPath + session.id,
		HTTPOnly: true, Secure: true, SameSite: "Strict", MaxAge: int(webJoinLifetime.Seconds()),
	})
}

func (s server) authenticateWebJoin(c fiber.Ctx) error {
	if !websocket.FastHTTPIsWebSocketUpgrade(c.RequestCtx()) {
		return fiber.ErrUpgradeRequired
	}
	if !slices.Contains(strings.Split(c.Get("Sec-WebSocket-Protocol"), ", "), transport.ProtoValue) {
		return fiber.ErrBadRequest
	}
	session := s.session(c.Params("session"))
	key := c.Cookies(webSessionCookie)
	if session == nil || key == "" {
		return fiber.ErrUnauthorized
	}
	session.mu.Lock()
	if time.Since(session.created) > webJoinLifetime || session.claimed ||
		subtle.ConstantTimeCompare(session.webKey, digest(key)) != 1 {
		session.mu.Unlock()
		return fiber.ErrUnauthorized
	}
	c.Locals(webSessionDigest, session.webLoginDigest)
	session.webKey, session.webLoginDigest = nil, nil
	session.mu.Unlock()
	return c.Next()
}
