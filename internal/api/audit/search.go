package audit

import (
	"strconv"
	"strings"
	"time"
)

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
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04",
	} {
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
			return "a.device in (select id from devices where host ilike ? or lastip ilike ? or team ilike ?)", []any{pat, pat, pat}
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
