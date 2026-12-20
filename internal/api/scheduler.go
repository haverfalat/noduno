package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/internal/actions"
	"noduno/internal/events"
	"noduno/internal/operations"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
)

func computeNextRun(schedType, expr, tz string, from time.Time) (*time.Time, error) {
	loc := time.UTC
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	now := from.In(loc)
	switch schedType {
	case "once":
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
			if t, err := time.ParseInLocation(layout, strings.TrimSpace(expr), loc); err == nil {
				u := t.UTC()
				return &u, nil
			}
		}
		return nil, fmt.Errorf("invalid once timestamp (use YYYY-MM-DD HH:MM)")
	case "interval":
		d, err := time.ParseDuration(strings.TrimSpace(expr))
		if err != nil || d < time.Minute {
			return nil, fmt.Errorf("invalid interval (min 1m, e.g. 15m, 1h)")
		}
		u := now.Add(d).UTC()
		return &u, nil
	case "daily":
		parts := strings.Split(strings.TrimSpace(expr), ":")
		if len(parts) != 2 {
			return nil, fmt.Errorf("daily format must be HH:MM")
		}
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, loc)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		u := next.UTC()
		return &u, nil
	case "weekly":
		u := now.AddDate(0, 0, 7).UTC()
		return &u, nil
	case "monthly":
		u := now.AddDate(0, 1, 0).UTC()
		return &u, nil
	case "cron":
		// Lightweight 5-field cron matcher (min hour dom mon dow) scanning up to 31 days.
		fields := strings.Fields(strings.TrimSpace(expr))
		if len(fields) != 5 {
			return nil, fmt.Errorf("cron expression must have 5 fields")
		}
		cand := now.Truncate(time.Minute).Add(time.Minute)
		for i := 0; i < 60*24*31; i++ {
			if cronFieldMatch(fields[0], cand.Minute()) &&
				cronFieldMatch(fields[1], cand.Hour()) &&
				cronFieldMatch(fields[2], cand.Day()) &&
				cronFieldMatch(fields[3], int(cand.Month())) &&
				cronFieldMatch(fields[4], int(cand.Weekday())) {
				u := cand.UTC()
				return &u, nil
			}
			cand = cand.Add(time.Minute)
		}
		return nil, fmt.Errorf("no matching cron time within 31 days")
	default:
		return nil, fmt.Errorf("unsupported schedule type: %s", schedType)
	}
}

func cronFieldMatch(spec string, val int) bool {
	if spec == "*" {
		return true
	}
	if strings.HasPrefix(spec, "*/") {
		step, err := strconv.Atoi(strings.TrimPrefix(spec, "*/"))
		return err == nil && step > 0 && val%step == 0
	}
	for _, part := range strings.Split(spec, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n == val {
			return true
		}
	}
	return false
}

func (s server) startScheduler() {
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for range tick.C {
			s.runDueSchedules()
		}
	}()
}

func (s server) runDueSchedules() {
	var due []struct {
		ID            int64
		Name          string
		ActionID      string
		Params        string
		TargetGroup   string
		TargetDevices string
		ScheduleType  string
		ScheduleExpr  string
		Timezone      string
		MaxRuns       int
		RunCount      int
		CreatedBy     string
	}
	_ = s.db.Raw(`select id, name, action_id, params::text as params, target_group, target_devices::text as target_devices,
		schedule_type, schedule_expr, timezone, max_runs, run_count, created_by
		from scheduled_jobs where status='active' and next_run_at is not null and next_run_at<=now()`).Scan(&due).Error

	for _, job := range due {
		nextStatus := "active"
		var nextRun *time.Time
		if job.ScheduleType == "once" || (job.MaxRuns > 0 && job.RunCount+1 >= job.MaxRuns) {
			nextStatus = "completed"
		} else if nr, err := computeNextRun(job.ScheduleType, job.ScheduleExpr, job.Timezone, time.Now()); err == nil {
			nextRun = nr
		}
		// Atomic claim prevents duplicate executions across restarts or overlapping ticks.
		res := s.db.Exec(`update scheduled_jobs set run_count=run_count+1, last_run_at=now(), status=?, next_run_at=?
			where id=? and status='active' and next_run_at<=now()`, nextStatus, nextRun, job.ID)
		if res.RowsAffected == 0 {
			continue
		}
		go s.executeScheduledJob(job.ID, job.Name, job.ActionID, job.TargetGroup, job.TargetDevices, job.CreatedBy)
	}
}

func (s server) executeScheduledJob(jobID int64, name, actionID, targetGroup, targetDevicesJSON, actor string) {
	var runID int64
	_ = s.db.Raw("insert into scheduled_runs(job_id, status, summary) values(?, ?, 'Executing…') returning id", jobID, string(operations.StateRunning)).Scan(&runID).Error

	def, ok := actions.ByID(actionID)
	if !ok || !def.ScheduleEligible {
		msg := fmt.Sprintf("Action %s is not eligible for scheduled execution", actionID)
		_ = s.db.Exec("update scheduled_runs set finished_at=now(), status=?, summary=? where id=?", string(operations.StateFailed), msg, runID).Error
		s.recordEvent(auditInput{Username: actor, Action: "schedule.run " + name, Result: string(operations.StateFailed), ErrText: msg, Category: events.CatScheduler})
		return
	}
	// Revalidate actor permission at execution time.
	if actor != "" && def.RequiredPermission != "" {
		dec := s.evaluatePermission(actor, def.RequiredPermission, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			msg := "Permission revoked before scheduled execution: " + dec.Reason
			_ = s.db.Exec("update scheduled_runs set finished_at=now(), status=?, summary=? where id=?", string(operations.StateFailed), msg, runID).Error
			s.recordEvent(auditInput{Username: actor, Action: "schedule.denied " + name, Result: "denied", ErrText: msg, Category: events.CatScheduler, Severity: events.SevWarn})
			return
		}
	}

	var ids []int64
	_ = json.Unmarshal([]byte(targetDevicesJSON), &ids)
	type devRow struct {
		ID   int64
		Host string
	}
	var targets []devRow
	if len(ids) > 0 {
		_ = s.db.Raw("select id, host from devices where id in ?", ids).Scan(&targets).Error
	} else if targetGroup != "" {
		_ = s.db.Raw("select id, host from devices where team=?", targetGroup).Scan(&targets).Error
	} else {
		_ = s.db.Raw("select id, host from devices").Scan(&targets).Error
	}

	onlineCnt, offlineCnt := 0, 0
	outs := make([]operations.TargetOutcome, 0, len(targets))
	for _, d := range targets {
		if !def.RequireOnline || s.presence.online(d.ID) {
			onlineCnt++
			outs = append(outs, operations.TargetOutcome{DeviceID: d.ID, Host: d.Host, State: operations.StateDispatched})
		} else {
			offlineCnt++
			outs = append(outs, operations.TargetOutcome{DeviceID: d.ID, Host: d.Host, State: operations.StateSkipped, Message: "Device offline"})
		}
	}
	st := operations.StateSucceeded
	if len(targets) > 0 && onlineCnt == 0 {
		st = operations.StateFailed
	} else if offlineCnt > 0 {
		st = operations.StatePartial
	}
	summary := fmt.Sprintf("Action %s · %d online / %d offline (total %d)", actionID, onlineCnt, offlineCnt, len(targets))
	raw, _ := json.Marshal(outs)
	_ = s.db.Exec("update scheduled_runs set finished_at=now(), status=?, summary=?, results=?::jsonb where id=?",
		string(st), summary, string(raw), runID).Error
	s.recordEvent(auditInput{
		Username: actor, Action: "schedule.run " + name + " (" + actionID + ")", Result: string(st),
		Category: events.CatScheduler, Metadata: map[string]any{"job_id": jobID, "action_id": actionID, "online": onlineCnt, "offline": offlineCnt},
	})
}

func (s server) listSchedules(c fiber.Ctx) error {
	var rows []struct {
		ID            int64
		Name          string
		Description   string
		ActionID      string
		Params        string
		TargetGroup   string
		TargetDevices string
		ScheduleType  string
		ScheduleExpr  string
		Timezone      string
		MaxRuns       int
		RunCount      int
		Status        string
		NextRunAt     string
		LastRunAt     string
		CreatedBy     string
	}
	q := `select id, name, description, action_id, params::text as params, target_group, target_devices::text as target_devices,
		schedule_type, schedule_expr, timezone, max_runs, run_count, status,
		coalesce(to_char(next_run_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as next_run_at,
		coalesce(to_char(last_run_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI'), '') as last_run_at,
		created_by from scheduled_jobs order by id desc`
	if err := s.db.Raw(q).Scan(&rows).Error; err != nil {
		return err
	}
	out := make([]protocol.ScheduledJob, 0, len(rows))
	for _, r := range rows {
		var devs []int64
		_ = json.Unmarshal([]byte(r.TargetDevices), &devs)
		out = append(out, protocol.ScheduledJob{
			ID: r.ID, Name: r.Name, Description: r.Description, ActionID: r.ActionID, Params: r.Params,
			TargetGroup: r.TargetGroup, TargetDevices: devs, ScheduleType: r.ScheduleType, ScheduleExpr: r.ScheduleExpr,
			Timezone: r.Timezone, MaxRuns: r.MaxRuns, RunCount: r.RunCount, Status: r.Status,
			NextRunAt: r.NextRunAt, LastRunAt: r.LastRunAt, CreatedBy: r.CreatedBy,
		})
	}
	return c.JSON(out)
}

func (s server) saveSchedule(c fiber.Ctx) error {
	var in protocol.ScheduledJob
	if !read(c, &in) || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.ActionID) == "" {
		return fiber.ErrBadRequest
	}
	// Validate action against canonical registry and scheduler eligibility.
	def, ok := actions.ByID(in.ActionID)
	if !ok {
		return fiber.NewError(400, "Unknown action: "+in.ActionID)
	}
	if !def.ScheduleEligible {
		return fiber.NewError(400, "Action "+in.ActionID+" cannot be scheduled")
	}
	if def.RequiredPermission != "" {
		dec := s.evaluatePermission(current(c).Username, def.RequiredPermission, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			return fiber.NewError(403, dec.Reason)
		}
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	if in.Params == "" || !json.Valid([]byte(in.Params)) {
		in.Params = "{}"
	}
	var paramMap map[string]string
	if err := json.Unmarshal([]byte(in.Params), &paramMap); err == nil {
		if err := actions.ValidateParams(in.ActionID, paramMap); err != nil {
			return err
		}
	}
	nextRun, err := computeNextRun(in.ScheduleType, in.ScheduleExpr, in.Timezone, time.Now())
	if err != nil {
		return fiber.NewError(400, err.Error())
	}
	devsJSON, _ := json.Marshal(in.TargetDevices)
	if in.ID > 0 {
		if err := s.db.Exec(`update scheduled_jobs set name=?, description=?, action_id=?, params=?::jsonb,
			target_group=?, target_devices=?::jsonb, schedule_type=?, schedule_expr=?, timezone=?, max_runs=?,
			next_run_at=?, updated_at=now() where id=?`,
			strings.TrimSpace(in.Name), in.Description, in.ActionID, in.Params,
			in.TargetGroup, string(devsJSON), in.ScheduleType, in.ScheduleExpr, in.Timezone, in.MaxRuns,
			nextRun, in.ID).Error; err != nil {
			return err
		}
	} else {
		if err := s.db.Raw(`insert into scheduled_jobs(name, description, action_id, params, target_group, target_devices, schedule_type, schedule_expr, timezone, max_runs, status, next_run_at, created_by)
			values(?,?,?,?::jsonb,?,?::jsonb,?,?,?,?,'active',?,?) returning id`,
			strings.TrimSpace(in.Name), in.Description, in.ActionID, in.Params,
			in.TargetGroup, string(devsJSON), in.ScheduleType, in.ScheduleExpr, in.Timezone, in.MaxRuns,
			nextRun, current(c).Username).Scan(&in.ID).Error; err != nil {
			return err
		}
	}
	s.recordEvent(auditInput{Username: current(c).Username, Action: "schedule.save " + in.Name, Category: "sysmgmt"})
	return c.JSON(in)
}

func (s server) setScheduleStatus(status string) fiber.Handler {
	return func(c fiber.Ctx) error {
		id, err := strconv.ParseInt(c.Params("id"), 10, 64)
		if err != nil {
			return fiber.ErrBadRequest
		}
		if err := changed(s.db.Exec("update scheduled_jobs set status=?, updated_at=now() where id=?", status, id), fiber.ErrNotFound); err != nil {
			return err
		}
		s.recordEvent(auditInput{Username: current(c).Username, Action: fmt.Sprintf("schedule.%s id=%d", status, id), Category: "sysmgmt"})
		return c.SendStatus(204)
	}
}

func (s server) runScheduleNow(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var job struct {
		Name, ActionID, TargetGroup, TargetDevices string
	}
	if err := s.db.Raw("select name, action_id, target_group, target_devices::text as target_devices from scheduled_jobs where id=?", id).Scan(&job).Error; err != nil || job.Name == "" {
		return fiber.ErrNotFound
	}
	go s.executeScheduledJob(id, job.Name, job.ActionID, job.TargetGroup, job.TargetDevices, current(c).Username)
	return c.SendStatus(202)
}

func (s server) deleteSchedule(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	if err := changed(s.db.Exec("delete from scheduled_jobs where id=?", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.recordEvent(auditInput{Username: current(c).Username, Action: fmt.Sprintf("schedule.delete id=%d", id), Category: "sysmgmt"})
	return c.SendStatus(204)
}

func (s server) listScheduleRuns(c fiber.Ctx) error {
	var runs []protocol.ScheduledRun
	q := `select r.id, r.job_id, j.name as job_name,
		to_char(r.started_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as started_at,
		coalesce(to_char(r.finished_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS'), '') as finished_at,
		r.status, r.summary, coalesce(r.results::text, '[]') as results
		from scheduled_runs r join scheduled_jobs j on j.id=r.job_id order by r.id desc limit 150`
	if err := s.db.Raw(q).Scan(&runs).Error; err != nil {
		return err
	}
	if runs == nil {
		runs = []protocol.ScheduledRun{}
	}
	return c.JSON(runs)
}
