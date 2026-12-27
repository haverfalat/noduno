package audit

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/protocol"
)

func (s *Handler) listAudit(c fiber.Ctx) error {
	limit := 200
	if q := c.Query("limit"); q != "" {
		if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= 5000 {
			limit = n
		}
	}
	offset := 0
	if o := c.Query("offset"); o != "" {
		if n, err := strconv.Atoi(o); err == nil && n >= 0 {
			offset = n
		}
	}
	where := []string{"1=1"}
	var args []any

	if !core.Current(c).Admin {
		where = append(where, "a.device in (select d.id from devices d join memberships m on m.team=d.team where m.username=?)")
		args = append(args, core.Current(c).Username)
	}

	addCommaOr := func(raw string, buildClause func(term string) (string, []any)) {
		terms := splitAuditTerms(raw)
		if len(terms) == 0 {
			return
		}
		var parts []string
		for _, t := range terms {
			clause, cArgs := buildClause(t)
			if clause != "" {
				parts = append(parts, clause)
				args = append(args, cArgs...)
			}
		}
		if len(parts) > 0 {
			where = append(where, "("+strings.Join(parts, " or ")+")")
		}
	}

	if dev := strings.TrimSpace(c.Query("device")); dev != "" {
		addCommaOr(dev, func(t string) (string, []any) {
			if id, err := strconv.ParseInt(t, 10, 64); err == nil {
				return "a.device=?", []any{id}
			}
			pat := "%" + t + "%"
			return "a.device in (select id from devices where host ilike ? or lastip ilike ? or team ilike ?)", []any{pat, pat, pat}
		})
	}
	if u := strings.TrimSpace(firstNonEmpty(c.Query("username"), c.Query("user"))); u != "" {
		addCommaOr(u, func(t string) (string, []any) {
			return "a.username ilike ?", []any{"%" + t + "%"}
		})
	}
	if act := strings.TrimSpace(c.Query("action")); act != "" {
		addCommaOr(act, func(t string) (string, []any) {
			return "a.action ilike ?", []any{"%" + t + "%"}
		})
	}
	if res := strings.TrimSpace(c.Query("result")); res != "" {
		addCommaOr(res, func(t string) (string, []any) {
			return "a.result ilike ?", []any{"%" + t + "%"}
		})
	}
	if strings.EqualFold(strings.TrimSpace(c.Query("errors_only")), "true") || c.Query("errors_only") == "1" {
		where = append(where, "(a.result <> 'ok' or a.error <> '')")
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" {
		addCommaOr(cat, func(t string) (string, []any) {
			return "lower(a.category)=lower(?)", []any{t}
		})
	}
	if sev := strings.TrimSpace(c.Query("severity")); sev != "" {
		addCommaOr(sev, func(t string) (string, []any) {
			return "upper(a.severity)=upper(?)", []any{t}
		})
	}
	if errQ := strings.TrimSpace(firstNonEmpty(c.Query("error"), c.Query("err"))); errQ != "" {
		where = append(where, "a.error ilike ?")
		args = append(args, "%"+errQ+"%")
	}
	if sess := strings.TrimSpace(c.Query("session")); sess != "" {
		where = append(where, "a.session ilike ?")
		args = append(args, "%"+sess+"%")
	}
	if tid := strings.TrimSpace(c.Query("trace_id")); tid != "" {
		where = append(where, "(a.trace_id ilike ? or a.request_id ilike ? or a.session ilike ?)")
		args = append(args, "%"+tid+"%", "%"+tid+"%", "%"+tid+"%")
	}
	if rid := strings.TrimSpace(c.Query("request_id")); rid != "" {
		where = append(where, "a.request_id ilike ?")
		args = append(args, "%"+rid+"%")
	}
	if h := strings.TrimSpace(c.Query("hash")); h != "" {
		where = append(where, "(a.record_hash ilike ? or a.prev_hash ilike ?)")
		args = append(args, "%"+h+"%", "%"+h+"%")
	}
	if meta := strings.TrimSpace(firstNonEmpty(c.Query("metadata"), c.Query("meta"))); meta != "" {
		where = append(where, "a.metadata::text ilike ?")
		args = append(args, "%"+meta+"%")
	}
	if fromRaw := strings.TrimSpace(c.Query("from")); fromRaw != "" {
		if ts, ok := parseAuditTime(fromRaw, false); ok {
			where = append(where, "a.at >= ?")
			args = append(args, ts)
		}
	}
	if toRaw := strings.TrimSpace(c.Query("to")); toRaw != "" {
		if ts, ok := parseAuditTime(toRaw, true); ok {
			where = append(where, "a.at <= ?")
			args = append(args, ts)
		}
	}
	if minMs := strings.TrimSpace(c.Query("min_duration_ms")); minMs != "" {
		if n, err := strconv.ParseInt(minMs, 10, 64); err == nil {
			where = append(where, "a.duration_ms >= ?")
			args = append(args, n)
		}
	}
	if maxMs := strings.TrimSpace(c.Query("max_duration_ms")); maxMs != "" {
		if n, err := strconv.ParseInt(maxMs, 10, 64); err == nil {
			where = append(where, "a.duration_ms <= ?")
			args = append(args, n)
		}
	}
	if minID := strings.TrimSpace(c.Query("min_id")); minID != "" {
		if n, err := strconv.ParseInt(minID, 10, 64); err == nil {
			where = append(where, "a.id >= ?")
			args = append(args, n)
		}
	}
	if maxID := strings.TrimSpace(c.Query("max_id")); maxID != "" {
		if n, err := strconv.ParseInt(maxID, 10, 64); err == nil {
			where = append(where, "a.id <= ?")
			args = append(args, n)
		}
	}

	if rawQ := strings.TrimSpace(c.Query("q")); rawQ != "" {
		for _, tok := range tokenizeAuditSearch(rawQ) {
			negate := false
			if strings.HasPrefix(tok, "-") && len(tok) > 1 {
				negate = true
				tok = tok[1:]
			}
			clause, cArgs := buildAuditTokenClause(tok)
			if clause == "" {
				continue
			}
			if negate {
				where = append(where, "not ("+clause+")")
			} else {
				where = append(where, "("+clause+")")
			}
			args = append(args, cArgs...)
		}
	}

	orderBy := "a.id desc"
	switch strings.TrimSpace(c.Query("sort")) {
	case "id_asc":
		orderBy = "a.id asc"
	case "duration_desc":
		orderBy = "a.duration_ms desc, a.id desc"
	case "duration_asc":
		orderBy = "a.duration_ms asc, a.id desc"
	}

	args = append(args, limit, offset)

	var events []protocol.AuditEvent
	q := `select a.id, to_char(a.at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at,
		a.username, a.device, coalesce(d.host, '') as device_host,
		coalesce(d.team, '') as device_group, coalesce(d.lastip, '') as device_ip,
		a.action, a.session, a.result, a.error,
		a.category, a.severity, a.request_id, a.trace_id, a.duration_ms,
		coalesce(a.metadata::text, '{}') as metadata, a.record_hash, coalesce(a.prev_hash, '') as prev_hash
		from audit a left join devices d on d.id = a.device where ` + strings.Join(where, " and ") + ` order by ` + orderBy + ` limit ? offset ?`
	if err := s.DB.Raw(q, args...).Scan(&events).Error; err != nil {
		return err
	}
	if c.Query("format") == "csv" {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"ID", "At", "Username", "DeviceID", "DeviceHost", "DeviceGroup", "DeviceIP", "Action", "Category", "Severity", "Session", "Result", "Error", "DurationMs", "TraceID", "RequestID", "Metadata", "RecordHash", "PrevHash"})
		for _, e := range events {
			_ = w.Write([]string{
				strconv.FormatInt(e.ID, 10), e.At, e.Username, strconv.FormatInt(e.Device, 10),
				e.DeviceHost, e.DeviceGroup, e.DeviceIP,
				e.Action, e.Category, e.Severity, e.Session, e.Result, e.Error,
				strconv.FormatInt(e.DurationMs, 10), e.TraceID, e.RequestID, e.Metadata, e.RecordHash, e.PrevHash,
			})
		}
		w.Flush()
		c.Set("Content-Type", "text/csv; charset=utf-8")
		return c.Send(buf.Bytes())
	}
	if events == nil {
		events = []protocol.AuditEvent{}
	}
	return c.JSON(events)
}
