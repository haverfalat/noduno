package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/events"
)

func redactBodyPreview(raw []byte, maxBytes int) any {
	if len(raw) == 0 {
		return nil
	}
	trimmed := raw
	if len(trimmed) > maxBytes {
		trimmed = trimmed[:maxBytes]
	}
	var m map[string]any
	if json.Unmarshal(trimmed, &m) == nil {
		return events.RedactMap(m)
	}
	var arr []any
	if json.Unmarshal(trimmed, &arr) == nil {
		if len(arr) > 20 {
			return map[string]any{"count": len(arr), "sample": arr[:20]}
		}
		return arr
	}
	s := string(trimmed)
	if len(raw) > maxBytes {
		s += "…(truncated)"
	}
	return s
}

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

// auditMiddleware records every administrative API request and response (with redacted payloads,
// HTTP status, latency, initiator, IP, and target device ID) into the tamper-evident audit log.
func (s server) auditMiddleware(c fiber.Ctx) error {
	start := time.Now()
	method := c.Method()
	path := c.Path()
	ip := c.IP()

	var reqCopy []byte
	if method != fiber.MethodGet && method != fiber.MethodHead && !strings.HasPrefix(path, "/releases/") {
		if body := c.BodyRaw(); len(body) > 0 {
			limit := min(len(body), 4096)
			reqCopy = make([]byte, limit)
			copy(reqCopy, body[:limit])
		}
	}

	err := c.Next()

	// Avoid recursive audit logging on POST /audit/ui (which records its own UI event directly).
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

	user := current(c).Username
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
		if err != nil {
			errText = err.Error()
		}
	}

	meta := map[string]any{
		"method":      method,
		"path":        path,
		"query":       string(c.Request().URI().QueryString()),
		"status":      status,
		"ip":          ip,
		"duration_ms": dur,
	}
	if rp := redactBodyPreview(reqCopy, 4096); rp != nil {
		meta["request"] = rp
	}
	if respBody := c.Response().Body(); len(respBody) > 0 {
		if sp := redactBodyPreview(respBody, 2048); sp != nil {
			meta["response"] = sp
		}
	}

	s.recordEvent(auditInput{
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
