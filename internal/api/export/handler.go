package export

import (
	"fmt"
	"noduno/internal/api/core"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/protocol"
)

type Handler struct{ *core.Env }

func (s *Handler) RunExport(c fiber.Ctx) error {
	var req protocol.ExportRequest
	if !core.ReadJSON(c, &req) {
		return fiber.ErrBadRequest
	}
	if req.Source == "" {
		req.Source = "devices"
	}
	if req.Format == "" {
		req.Format = "csv"
	}
	if req.Limit <= 0 || req.Limit > 5000 {
		req.Limit = 1000
	}
	if req.Preview && req.Limit > 25 {
		req.Limit = 25
	}

	headers, rows, err := s.collectExportTable(c, req)
	if err != nil {
		return err
	}

	if req.Preview {
		return c.JSON(map[string]any{"headers": headers, "rows": rows, "count": len(rows)})
	}

	var data []byte
	var contentType, ext string
	switch strings.ToLower(req.Format) {
	case "csv":
		data = CSV(headers, rows)
		contentType, ext = "text/csv; charset=utf-8", "csv"
	case "json":
		data = JSONTable(headers, rows)
		contentType, ext = "application/json", "json"
	case "jsonl":
		data = JSONL(headers, rows)
		contentType, ext = "application/x-ndjson", "jsonl"
	case "txt":
		data = TXT(headers, rows)
		contentType, ext = "text/plain; charset=utf-8", "txt"
	case "xlsx":
		data = XLSX(req.Source, headers, rows)
		contentType, ext = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx"
	case "pdf":
		data = PDF("Noduno Export: "+req.Source, headers, rows)
		contentType, ext = "application/pdf", "pdf"
	case "zip":
		data = ZIPBundle(req.Source, headers, rows)
		contentType, ext = "application/zip", "zip"
	default:
		return fiber.NewError(400, "Unsupported format: "+req.Format)
	}

	s.RecordEvent(core.AuditInput{
		Username: core.Current(c).Username, Action: fmt.Sprintf("export.%s.%s", req.Source, ext),
		Category: "audit", Severity: "INFO",
		Metadata: map[string]any{"rows": len(rows), "bytes": len(data), "format": ext},
	})
	c.Set("Content-Type", contentType)
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="noduno-%s-%s.%s"`, req.Source, time.Now().UTC().Format("20060102-150405"), ext))
	return c.Send(data)
}

func (s *Handler) collectExportTable(c fiber.Ctx, req protocol.ExportRequest) ([]string, [][]string, error) {
	q := strings.ToLower(strings.TrimSpace(req.Query))
	match := func(cols []string) bool {
		if q == "" {
			return true
		}
		return strings.Contains(strings.ToLower(strings.Join(cols, " ")), q)
	}

	switch req.Source {
	case "devices":
		headers := []string{"ID", "Host", "Group", "OS", "Arch", "CPUs", "MemoryMB", "Version", "IP", "LastSeen"}
		var devs []struct {
			ID       int64
			Host     string
			Team     string
			OS       string
			Arch     string
			CPUs     int
			Memory   uint64
			Version  string
			LastIP   string
			LastSeen string
		}
		sqlQ := `select id, host, team, os, arch, cpus, coalesce(memory,0) as memory, coalesce(version,'') as version,
			coalesce(lastip,'') as lastip, to_char(seen at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as last_seen
			from devices`
		var args []any
		if !core.Current(c).Admin {
			sqlQ += " where team in (select team from memberships where username=?)"
			args = append(args, core.Current(c).Username)
		}
		sqlQ += " order by host limit ?"
		args = append(args, req.Limit)
		if err := s.DB.Raw(sqlQ, args...).Scan(&devs).Error; err != nil {
			return nil, nil, err
		}
		var rows [][]string
		for _, d := range devs {
			if req.Group != "" && d.Team != req.Group {
				continue
			}
			r := []string{fmt.Sprint(d.ID), d.Host, d.Team, d.OS, d.Arch, fmt.Sprint(d.CPUs), fmt.Sprint(d.Memory >> 20), d.Version, d.LastIP, d.LastSeen}
			if match(r) {
				rows = append(rows, r)
			}
		}
		return headers, rows, nil

	case "audit":
		headers := []string{"ID", "TimeUTC", "Severity", "Category", "User", "Device", "Action", "Result", "RequestID", "TraceID", "RecordHash"}
		var events []protocol.AuditEvent
		sqlQ := `select id, to_char(at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as at, severity, category,
			username, device, action, result, request_id, trace_id, record_hash
			from audit order by id desc limit ?`
		if err := s.DB.Raw(sqlQ, req.Limit).Scan(&events).Error; err != nil {
			return nil, nil, err
		}
		var rows [][]string
		for _, e := range events {
			if req.Category != "" && e.Category != req.Category {
				continue
			}
			if req.Severity != "" && e.Severity != req.Severity {
				continue
			}
			r := []string{fmt.Sprint(e.ID), e.At, e.Severity, e.Category, e.Username, fmt.Sprint(e.Device), e.Action, e.Result, e.RequestID, e.TraceID, e.RecordHash}
			if match(r) {
				rows = append(rows, r)
			}
		}
		return headers, rows, nil

	case "accounts":
		if !s.EvaluatePermission(core.Current(c).Username, "accounts.view", "global", "").Allowed {
			return nil, nil, fiber.ErrForbidden
		}
		headers := []string{"Username", "DisplayName", "Email", "Status", "Admin", "CreatedAt", "LastLogin"}
		var accts []struct {
			Username, DisplayName, Email, Status, CreatedAt, LastLogin string
			Admin                                                      bool
		}
		_ = s.DB.Raw(`select username, display_name, email, status, admin,
			to_char(created_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI') as created_at,
			coalesce(to_char(last_login at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as last_login
			from users order by username limit ?`, req.Limit).Scan(&accts).Error
		var rows [][]string
		for _, a := range accts {
			r := []string{a.Username, a.DisplayName, a.Email, a.Status, strconv.FormatBool(a.Admin), a.CreatedAt, a.LastLogin}
			if match(r) {
				rows = append(rows, r)
			}
		}
		return headers, rows, nil

	case "roles":
		headers := []string{"ID", "Name", "System", "Description", "Permissions"}
		var roles []struct {
			ID          int64
			Name        string
			System      bool
			Description string
			Permissions string
		}
		_ = s.DB.Raw("select id, name, system, description, permissions::text as permissions from roles order by id").Scan(&roles).Error
		var rows [][]string
		for _, r := range roles {
			row := []string{fmt.Sprint(r.ID), r.Name, strconv.FormatBool(r.System), r.Description, r.Permissions}
			if match(row) {
				rows = append(rows, row)
			}
		}
		return headers, rows, nil

	case "schedules":
		headers := []string{"ID", "Name", "Action", "ScheduleType", "Expression", "Timezone", "Status", "RunCount", "NextRunUTC"}
		var jobs []struct {
			ID                                                                      int64
			Name, ActionID, ScheduleType, ScheduleExpr, Timezone, Status, NextRunAt string
			RunCount                                                                int
		}
		_ = s.DB.Raw(`select id, name, action_id, schedule_type, schedule_expr, timezone, status, run_count,
			coalesce(to_char(next_run_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as next_run_at
			from scheduled_jobs order by id desc limit ?`, req.Limit).Scan(&jobs).Error
		var rows [][]string
		for _, j := range jobs {
			row := []string{fmt.Sprint(j.ID), j.Name, j.ActionID, j.ScheduleType, j.ScheduleExpr, j.Timezone, j.Status, fmt.Sprint(j.RunCount), j.NextRunAt}
			if match(row) {
				rows = append(rows, row)
			}
		}
		return headers, rows, nil

	default:
		return nil, nil, fiber.NewError(400, "Unsupported export source: "+req.Source)
	}
}
