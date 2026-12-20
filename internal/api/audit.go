package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/events"
	"noduno/internal/protocol"
)

type auditInput struct {
	Username   string
	Device     int64
	Action     string
	Session    string
	Result     string
	ErrText    string
	Category   string
	Severity   string
	RequestID  string
	TraceID    string
	DurationMs int64
	Metadata   map[string]any
}

func inferCategory(action string) string {
	return events.InferCategory(action)
}

func (s server) recordEvent(in auditInput) {
	if in.Result == "" {
		in.Result = "ok"
	}
	if in.Category == "" {
		in.Category = inferCategory(in.Action)
	}
	if in.Severity == "" {
		if in.Result != "ok" {
			in.Severity = events.SevError
		} else {
			in.Severity = events.SevInfo
		}
	}
	if in.RequestID == "" {
		in.RequestID = protocol.NewID()[:12]
	}
	if in.TraceID == "" {
		if in.Session != "" {
			in.TraceID = in.Session
		} else {
			in.TraceID = in.RequestID
		}
	}
	metaJSON := "{}"
	if len(in.Metadata) > 0 {
		if b, err := json.Marshal(events.RedactMap(in.Metadata)); err == nil {
			metaJSON = string(b)
		}
	}
	var prev string
	_ = s.db.Raw("select coalesce(record_hash, '') from audit order by id desc limit 1").Scan(&prev).Error
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%s|%s|%s|%s|%s|%s|%s",
		prev, ts, in.Device, in.Username, in.Category, in.Severity, in.Action, in.Session, in.Result, in.ErrText)))
	recHash := hex.EncodeToString(sum[:])
	_ = s.db.Exec(
		`insert into audit(username,device,action,session,result,error,category,severity,request_id,trace_id,duration_ms,metadata,prev_hash,record_hash)
		 values(?,?,?,?,?,?,?,?,?,?,?,?::jsonb,?,?)`,
		in.Username, in.Device, in.Action, in.Session, in.Result, in.ErrText,
		in.Category, in.Severity, in.RequestID, in.TraceID, in.DurationMs, metaJSON, prev, recHash,
	).Error
}

func (s server) recordAudit(username string, device int64, action, session, result, errText string) {
	s.recordEvent(auditInput{
		Username: username, Device: device, Action: action, Session: session, Result: result, ErrText: errText,
	})
}

// uiAuditEvent records Admin console UI clicks, navigation, and operator actions.
func (s server) uiAuditEvent(c fiber.Ctx) error {
	var in struct {
		DeviceID int64          `json:"device_id"`
		Action   string         `json:"action"`
		Detail   string         `json:"detail"`
		Metadata map[string]any `json:"metadata"`
	}
	if !read(c, &in) || strings.TrimSpace(in.Action) == "" {
		return fiber.ErrBadRequest
	}
	act := strings.TrimSpace(in.Action)
	if !strings.HasPrefix(act, "ui.") {
		act = "ui." + act
	}
	if in.Detail != "" {
		act += " " + in.Detail
	}
	if len(act) > 512 {
		act = act[:512]
	}
	meta := in.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	meta["ip"] = c.IP()
	s.recordEvent(auditInput{
		Username: current(c).Username,
		Device:   in.DeviceID,
		Action:   act,
		Category: events.InferCategory(act),
		Severity: events.SevInfo,
		Metadata: meta,
	})
	return c.SendStatus(204)
}

// agentEvents ingests autonomous device activity events (USB, drives, optical media, sessions, apps)
// into the centralized tamper-evident audit log.
func (s server) agentEvents(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	var batch []protocol.AgentEvent
	if !read(c, &batch) || len(batch) == 0 || len(batch) > 50 {
		return fiber.ErrBadRequest
	}
	for _, ev := range batch {
		act := strings.TrimSpace(ev.Action)
		if act == "" || len(act) > 256 {
			continue
		}
		if ev.Detail != "" {
			act = act + " · " + ev.Detail
			if len(act) > 512 {
				act = act[:512]
			}
		}
		cat := ev.Category
		if cat == "" {
			cat = events.InferCategory(ev.Action)
		}
		sev := ev.Severity
		if sev == "" {
			sev = events.SevInfo
		}
		s.recordEvent(auditInput{
			Username: "device-agent",
			Device:   id,
			Action:   act,
			Category: cat,
			Severity: sev,
			Result:   "ok",
			Metadata: ev.Metadata,
		})
	}
	return c.SendStatus(204)
}

func (s server) listAudit(c fiber.Ctx) error {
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

	if !current(c).Admin {
		where = append(where, "a.device in (select d.id from devices d join memberships m on m.team=d.team where m.username=?)")
		args = append(args, current(c).Username)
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
			return "a.device in (select id from devices where name ilike ? or hostname ilike ? or ip ilike ?)", []any{pat, pat, pat}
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

	// Global smart query q: supports plain text, quoted phrases, negation (-term),
	// and field prefixes (user:, device:, action:, result:, cat:/category:, sev:/severity:,
	// trace:, req:, session:, err:/error:, meta:, hash:, min_ms:, max_ms:, after:, before:).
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
		a.username, a.device, a.action, a.session, a.result, a.error,
		a.category, a.severity, a.request_id, a.trace_id, a.duration_ms,
		coalesce(a.metadata::text, '{}') as metadata, a.record_hash
		from audit a where ` + strings.Join(where, " and ") + ` order by ` + orderBy + ` limit ? offset ?`
	if err := s.db.Raw(q, args...).Scan(&events).Error; err != nil {
		return err
	}
	if c.Query("format") == "csv" {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"ID", "At", "Username", "Device", "Action", "Category", "Severity", "Session", "Result", "Error", "DurationMs", "TraceID", "RequestID", "RecordHash"})
		for _, e := range events {
			_ = w.Write([]string{
				strconv.FormatInt(e.ID, 10), e.At, e.Username, strconv.FormatInt(e.Device, 10),
				e.Action, e.Category, e.Severity, e.Session, e.Result, e.Error,
				strconv.FormatInt(e.DurationMs, 10), e.TraceID, e.RequestID, e.RecordHash,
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

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func splitAuditTerms(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseAuditTime(raw string, endOfDay bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		t = t.UTC()
		if endOfDay {
			t = t.Add(24*time.Hour - time.Microsecond)
		}
		return t, true
	}
	return time.Time{}, false
}

func tokenizeAuditSearch(raw string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == ' ' || ch == '\t' || ch == '\n') {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func buildAuditTokenClause(tok string) (string, []any) {
	if idx := strings.IndexByte(tok, ':'); idx > 0 && idx < len(tok)-1 {
		key := strings.ToLower(tok[:idx])
		val := strings.TrimSpace(tok[idx+1:])
		pat := "%" + val + "%"
		switch key {
		case "user", "username":
			return "a.username ilike ?", []any{pat}
		case "device", "dev":
			if id, err := strconv.ParseInt(val, 10, 64); err == nil {
				return "a.device=?", []any{id}
			}
			return "a.device in (select id from devices where name ilike ? or hostname ilike ? or ip ilike ?)", []any{pat, pat, pat}
		case "action", "act":
			return "a.action ilike ?", []any{pat}
		case "result", "res":
			return "a.result ilike ?", []any{pat}
		case "cat", "category":
			return "lower(a.category)=lower(?)", []any{val}
		case "sev", "severity":
			return "upper(a.severity)=upper(?)", []any{val}
		case "err", "error":
			return "a.error ilike ?", []any{pat}
		case "trace", "trace_id":
			return "(a.trace_id ilike ? or a.request_id ilike ?)", []any{pat, pat}
		case "req", "request", "request_id":
			return "a.request_id ilike ?", []any{pat}
		case "session", "sess":
			return "a.session ilike ?", []any{pat}
		case "meta", "metadata":
			return "a.metadata::text ilike ?", []any{pat}
		case "hash":
			return "(a.record_hash ilike ? or a.prev_hash ilike ?)", []any{pat, pat}
		case "min_ms":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				return "a.duration_ms >= ?", []any{n}
			}
		case "max_ms":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				return "a.duration_ms <= ?", []any{n}
			}
		case "after", "from":
			if ts, ok := parseAuditTime(val, false); ok {
				return "a.at >= ?", []any{ts}
			}
		case "before", "to":
			if ts, ok := parseAuditTime(val, true); ok {
				return "a.at <= ?", []any{ts}
			}
		}
	}
	pat := "%" + tok + "%"
	return "(a.username ilike ? or a.action ilike ? or a.result ilike ? or a.error ilike ? or a.category ilike ? or a.severity ilike ? or a.session ilike ? or a.request_id ilike ? or a.trace_id ilike ? or a.record_hash ilike ? or a.metadata::text ilike ? or a.device::text ilike ? or a.id::text ilike ?)",
		[]any{pat, pat, pat, pat, pat, pat, pat, pat, pat, pat, pat, pat, pat}
}

func (s server) deviceHistory(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var allowed bool
	if current(c).Admin {
		allowed = true
	} else {
		allowed = s.evaluatePermission(current(c).Username, "devices.view", "device", strconv.FormatInt(id, 10)).Allowed
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	var hist protocol.DeviceHistory
	_ = s.db.Raw(`select id, device, event, to_char(at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at,
		duration_s, version, ip from connection_events where device=? order by id desc limit 100`, id).Scan(&hist.Connections).Error
	_ = s.db.Raw(`select to_char(at at time zone 'UTC', 'HH24:MI:SS') as at,
		cpu_pct, mem_pct, disk_pct, net_rx_bps, net_tx_bps, battery_pct, temp_c
		from metrics_history where device=? order by id desc limit 120`, id).Scan(&hist.Metrics).Error
	if hist.Connections == nil {
		hist.Connections = []protocol.ConnectionEvent{}
	}
	if hist.Metrics == nil {
		hist.Metrics = []protocol.MetricPoint{}
	}
	return c.JSON(hist)
}

func (s server) revokeDevice(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	allowed, err := s.canOperate(c, id)
	if err != nil {
		return err
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	// Rotate digest to an unusable random-like marker so previously issued credentials can never reconnect,
	// while preserving audit records and decommissioning history.
	revokedDigest := digest("revoked:" + protocol.NewID() + ":" + strconv.FormatInt(id, 10))
	res := s.db.Exec("update devices set digest=?, revoked_at=now() where id=?", revokedDigest, id)
	if err := changed(res, fiber.ErrNotFound); err != nil {
		return err
	}
	s.presence.replace(id, nil)
	s.closeDeviceSessions(id)
	_ = s.db.Exec("insert into connection_events(device,event,ip) values(?,?,?)", id, "decommissioned", c.IP()).Error
	s.recordAudit(current(c).Username, id, "device.revoke", "", "ok", "")
	s.changes.notify()
	return c.SendStatus(204)
}

func (s server) agentDecommission(c fiber.Ctx) error {
	id, err := s.deviceByDigest(c)
	if err != nil {
		return err
	}
	revokedDigest := digest("decommissioned:" + protocol.NewID() + ":" + strconv.FormatInt(id, 10))
	res := s.db.Exec("update devices set digest=?, revoked_at=now() where id=? and digest=?", revokedDigest, id, bearer(c))
	if err := changed(res, fiber.ErrUnauthorized); err != nil {
		s.recordAudit("agent", id, "agent.uninstall.decommission", "", "failed", "credential revocation failed")
		return err
	}
	s.presence.replace(id, nil)
	s.closeDeviceSessions(id)
	_ = s.db.Exec("insert into connection_events(device,event,ip) values(?,?,?)", id, "decommissioned", c.IP()).Error
	s.recordAudit("agent", id, "agent.uninstall.decommission", "", "ok", "")
	s.changes.notify()
	return c.SendStatus(204)
}

func (s server) closeDeviceSessions(deviceID int64) {
	s.sessions.Lock()
	var conns []*remoteSession
	for _, x := range s.sessions.items {
		if x.device == deviceID {
			conns = append(conns, x)
		}
	}
	s.sessions.Unlock()
	for _, x := range conns {
		x.mu.Lock()
		if x.agent != nil {
			_ = x.agent.Close()
		}
		x.mu.Unlock()
	}
}
