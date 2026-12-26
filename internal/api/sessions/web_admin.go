package sessions

import (
	"crypto/rand"
	"crypto/subtle"
	"net/url"
	"noduno/internal/api/core"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v3"
	"noduno/pkg/transport"
)

const (
	webSessionCookie = "noduno-web-join"
	webSessionPath   = "/web/sessions/"
	webJoinLifetime  = 30 * time.Second
	webJSONProto     = "noduno-json"
)

func (s *Handler) registerWebAdmin(app *fiber.App, dir string) {
	app.Post("/web/devices/:id/sessions", requireWebOrigin, s.Authenticate, func(c fiber.Ctx) error {
		return s.createRemoteSession(c, true)
	})
	app.Get(webSessionPath+":session", requireWebOrigin, s.authenticateWebJoin, s.Authenticate, s.adminSession)
	if dir == "" {
		return
	}
	absDir, _ := filepath.Abs(dir)
	serveSPA := func(c fiber.Ctx) error {
		sub := strings.TrimPrefix(c.Path(), "/web")
		sub = strings.TrimPrefix(sub, "/")
		if sub != "" {
			clean := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(sub)))
			if strings.HasPrefix(clean, absDir+string(os.PathSeparator)) {
				if st, err := os.Stat(clean); err == nil && !st.IsDir() {
					return c.SendFile(clean)
				}
			}
		}
		c.Set("Cache-Control", "no-store")
		return c.SendFile(filepath.Join(absDir, "index.html"))
	}
	app.Get("/web", serveSPA)
	app.Get("/_app/*", func(c fiber.Ctx) error {
		sub := strings.TrimPrefix(c.Path(), "/")
		clean := filepath.Clean(filepath.Join(absDir, filepath.FromSlash(sub)))
		if strings.HasPrefix(clean, absDir+string(os.PathSeparator)) {
			if st, err := os.Stat(clean); err == nil && !st.IsDir() {
				return c.SendFile(clean)
			}
		}
		return fiber.ErrNotFound
	})
	app.Get("/web/*", serveSPA)
}

func isDesktopOrigin(origin string) bool {
	return origin == "http://tauri.localhost" ||
		origin == "https://tauri.localhost" ||
		origin == "tauri://localhost" ||
		origin == "http://localhost:5173" ||
		origin == "http://127.0.0.1:5173"
}

func requireWebOrigin(c fiber.Ctx) error {
	rawOrigin := c.Get("Origin")
	if isDesktopOrigin(rawOrigin) {
		return c.Next()
	}
	origin, err := url.Parse(rawOrigin)
	if err != nil || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" ||
		origin.Fragment != "" || origin.User != nil ||
		!strings.EqualFold(origin.Host, string(c.Request().Header.Host())) {
		return fiber.ErrForbidden
	}

	if site := c.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return fiber.ErrForbidden
	}
	if host := origin.Hostname(); origin.Scheme != "https" &&
		!(origin.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasPrefix(host, "10.") || strings.HasPrefix(host, "192.168."))) {
		return fiber.ErrForbidden
	}
	return c.Next()
}

func setWebSessionCookie(c fiber.Ctx, session *remoteSession) {
	key := rand.Text()
	session.webKey = core.Digest(key)
	session.webLoginDigest = core.Bearer(c)
	isHTTPS := strings.EqualFold(c.Protocol(), "https") || strings.EqualFold(c.Get("X-Forwarded-Proto"), "https")
	c.Cookie(&fiber.Cookie{
		Name: webSessionCookie, Value: key, Path: webSessionPath + session.id,
		HTTPOnly: true, Secure: isHTTPS, SameSite: "Strict", MaxAge: int(webJoinLifetime.Seconds()),
	})
	if isDesktopOrigin(c.Get("Origin")) {
		c.Set("X-Noduno-Web-Key", key)
	}
}

func (s *Handler) authenticateWebJoin(c fiber.Ctx) error {
	if !websocket.FastHTTPIsWebSocketUpgrade(c.RequestCtx()) {
		return fiber.ErrUpgradeRequired
	}
	rawProtos := strings.Split(c.Get("Sec-WebSocket-Protocol"), ",")
	protos := make([]string, 0, len(rawProtos))
	for _, p := range rawProtos {
		if t := strings.TrimSpace(p); t != "" {
			protos = append(protos, t)
		}
	}
	if !slices.Contains(protos, transport.ProtoValue) && !slices.Contains(protos, webJSONProto) {
		return fiber.ErrBadRequest
	}
	session := s.session(c.Params("session"))
	key := c.Cookies(webSessionCookie)
	if key == "" && isDesktopOrigin(c.Get("Origin")) {
		for _, p := range protos {
			if k, ok := strings.CutPrefix(p, "noduno-key."); ok && k != "" {
				key = k
				break
			}
		}
	}
	if session == nil || key == "" {
		return fiber.ErrUnauthorized
	}
	session.mu.Lock()
	if time.Since(session.created) > webJoinLifetime || session.claimed ||
		subtle.ConstantTimeCompare(session.webKey, core.Digest(key)) != 1 {
		session.mu.Unlock()
		return fiber.ErrUnauthorized
	}
	c.Locals(core.WebSessionDigestKey, session.webLoginDigest)
	session.webKey, session.webLoginDigest = nil, nil
	session.mu.Unlock()
	return c.Next()
}
