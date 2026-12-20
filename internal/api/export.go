package api

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/protocol"
)

func (s server) runExport(c fiber.Ctx) error {
	var req protocol.ExportRequest
	if !read(c, &req) {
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
		data = encodeCSV(headers, rows)
		contentType, ext = "text/csv; charset=utf-8", "csv"
	case "json":
		data = encodeJSONTable(headers, rows)
		contentType, ext = "application/json", "json"
	case "jsonl":
		data = encodeJSONL(headers, rows)
		contentType, ext = "application/x-ndjson", "jsonl"
	case "txt":
		data = encodeTXT(headers, rows)
		contentType, ext = "text/plain; charset=utf-8", "txt"
	case "xlsx":
		data = encodeXLSX(req.Source, headers, rows)
		contentType, ext = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx"
	case "pdf":
		data = encodeSimplePDF("Noduno Export: "+req.Source, headers, rows)
		contentType, ext = "application/pdf", "pdf"
	case "zip":
		data = encodeZIPBundle(req.Source, headers, rows)
		contentType, ext = "application/zip", "zip"
	default:
		return fiber.NewError(400, "Unsupported format: "+req.Format)
	}

	s.recordEvent(auditInput{
		Username: current(c).Username, Action: fmt.Sprintf("export.%s.%s", req.Source, ext),
		Category: "audit", Severity: "INFO",
		Metadata: map[string]any{"rows": len(rows), "bytes": len(data), "format": ext},
	})
	c.Set("Content-Type", contentType)
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="noduno-%s-%s.%s"`, req.Source, time.Now().UTC().Format("20060102-150405"), ext))
	return c.Send(data)
}

func (s server) collectExportTable(c fiber.Ctx, req protocol.ExportRequest) ([]string, [][]string, error) {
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
		if !current(c).Admin {
			sqlQ += " where team in (select team from memberships where username=?)"
			args = append(args, current(c).Username)
		}
		sqlQ += " order by host limit ?"
		args = append(args, req.Limit)
		if err := s.db.Raw(sqlQ, args...).Scan(&devs).Error; err != nil {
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
		if err := s.db.Raw(sqlQ, req.Limit).Scan(&events).Error; err != nil {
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
		if !s.evaluatePermission(current(c).Username, "accounts.view", "global", "").Allowed {
			return nil, nil, fiber.ErrForbidden
		}
		headers := []string{"Username", "DisplayName", "Email", "Status", "Admin", "CreatedAt", "LastLogin"}
		var accts []struct {
			Username, DisplayName, Email, Status, CreatedAt, LastLogin string
			Admin                                                      bool
		}
		_ = s.db.Raw(`select username, display_name, email, status, admin,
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
		_ = s.db.Raw("select id, name, system, description, permissions::text as permissions from roles order by id").Scan(&roles).Error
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
			ID                                                                        int64
			Name, ActionID, ScheduleType, ScheduleExpr, Timezone, Status, NextRunAt string
			RunCount                                                                  int
		}
		_ = s.db.Raw(`select id, name, action_id, schedule_type, schedule_expr, timezone, status, run_count,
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

func encodeCSV(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(headers)
	for _, r := range rows {
		_ = w.Write(r)
	}
	w.Flush()
	return buf.Bytes()
}

func encodeJSONTable(headers []string, rows [][]string) []byte {
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		obj := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(r) {
				obj[h] = r[i]
			}
		}
		out = append(out, obj)
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return b
}

func encodeJSONL(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	for _, r := range rows {
		obj := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(r) {
				obj[h] = r[i]
			}
		}
		b, _ := json.Marshal(obj)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func encodeTXT(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	buf.WriteString(strings.Join(headers, "\t") + "\n")
	buf.WriteString(strings.Repeat("-", 80) + "\n")
	for _, r := range rows {
		buf.WriteString(strings.Join(r, "\t") + "\n")
	}
	return buf.Bytes()
}

func encodeZIPBundle(source string, headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		if f, err := zw.Create(name); err == nil {
			_, _ = f.Write(data)
		}
	}
	add(source+".csv", encodeCSV(headers, rows))
	add(source+".json", encodeJSONTable(headers, rows))
	add(source+".txt", encodeTXT(headers, rows))
	_ = zw.Close()
	return buf.Bytes()
}

// encodeXLSX writes a standards-compliant minimal OOXML .xlsx workbook with zero external dependencies.
func encodeXLSX(sheetName string, headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		if f, err := zw.Create(name); err == nil {
			_, _ = f.Write([]byte(content))
		}
	}
	add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
</Types>`)
	add("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`)
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="`+xmlEscape(sheetName)+`" sheetId="1" r:id="rId1"/></sheets>
</workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
</Relationships>`)

	var sheet bytes.Buffer
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeRow := func(rIdx int, cols []string) {
		fmt.Fprintf(&sheet, `<row r="%d">`, rIdx)
		for _, v := range cols {
			sheet.WriteString(`<c t="inlineStr"><is><t>`)
			sheet.WriteString(xmlEscape(v))
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	writeRow(1, headers)
	for i, r := range rows {
		writeRow(i+2, r)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	add("xl/worksheets/sheet1.xml", sheet.String())
	_ = zw.Close()
	return buf.Bytes()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// encodeSimplePDF writes a valid PDF 1.4 tabular report using standard Type1 Helvetica font.
func encodeSimplePDF(title string, headers []string, rows [][]string) []byte {
	esc := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, "(", `\(`)
		s = strings.ReplaceAll(s, ")", `\)`)
		if len(s) > 100 {
			s = s[:100] + "..."
		}
		return s
	}
	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 12 Tf\n36 760 Td\n(" + esc(title) + ") Tj\n/F1 8 Tf\n0 -18 Td\n")
	stream.WriteString("(" + esc(strings.Join(headers, " | ")) + ") Tj\n0 -12 Td\n")
	maxRows := min(len(rows), 58)
	for i := 0; i < maxRows; i++ {
		stream.WriteString("(" + esc(strings.Join(rows[i], " | ")) + ") Tj\n0 -11 Td\n")
	}
	stream.WriteString("ET\n")
	stBytes := stream.Bytes()

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 6)
	writeObj := func(n int, body string) {
		offsets[n] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>")
	writeObj(4, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stBytes), string(stBytes)))
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	xref := pdf.Len()
	pdf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return pdf.Bytes()
}
