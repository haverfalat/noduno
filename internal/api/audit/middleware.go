package audit

import (
	"net/http"
	"noduno/internal/api/core"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/events"
)

func extractDeviceIDFromPath(path string) int64 {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) >= 2 && parts[0] == "devices" {
		if id, err := strconv.ParseInt(parts[1], 10, 64); err == nil && id > 0 {
			return id
		}
	}
	return 0
}

func skipRoutinePollAudit(method, path string, status int) bool {
	if status >= 400 || method != fiber.MethodGet {
		return false
	}
	switch {
	case path == "/inventory",
		path == "/inventory/changes",
		path == "/audio/changes",
		path == "/audit",
		path == "/transport/stats",
		strings.HasPrefix(path, "/sessions/"):
		return true
	}
	return false
}

func (s *Handler) Middleware(c fiber.Ctx) error {
	start := time.Now()
	method := c.Method()
	path := c.Path()
	ip := c.IP()

	err := c.Next()

	if path == "/audit/ui" {
		return err
	}

	status := c.Response().StatusCode()
	if err != nil {
		if fe, ok := err.(*fiber.Error); ok {
			status = fe.Code
		} else if status < 400 {
			status = 500
		}
	}
	if skipRoutinePollAudit(method, path, status) {
		return err
	}

	user := core.Current(c).Username
	if user == "" {
		return err
	}
	dur := time.Since(start).Milliseconds()
	devID := extractDeviceIDFromPath(path)

	res := "ok"
	sev := events.SevInfo
	errText := ""
	if status >= 400 {
		res = "error"
		if status == 401 || status == 403 {
			res = "denied"
			sev = events.SevWarn
		} else if status >= 500 {
			sev = events.SevError
		} else {
			sev = events.SevWarn
		}
		errText = http.StatusText(status)
	}

	meta := map[string]any{
		"method":      method,
		"path":        path,
		"status":      status,
		"ip":          ip,
		"duration_ms": dur,
	}
	s.RecordEvent(core.AuditInput{
		Username:   user,
		Device:     devID,
		Action:     "api." + strings.ToLower(method) + " " + path,
		Result:     res,
		ErrText:    errText,
		Category:   events.InferCategory(path),
		Severity:   sev,
		DurationMs: dur,
		Metadata:   meta,
	})
	return err
}
