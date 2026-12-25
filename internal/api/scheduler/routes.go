package scheduler

import (
	"encoding/json"
	"fmt"
	"noduno/internal/api/core"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"noduno/pkg/core/actions"
	"noduno/pkg/core/permissions"
	"noduno/pkg/protocol"
)

type Handler struct{ *core.Env }

func (s *Handler) listSchedules(c fiber.Ctx) error {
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
	if err := s.DB.Raw(q).Scan(&rows).Error; err != nil {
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

func (s *Handler) saveSchedule(c fiber.Ctx) error {
	var in protocol.ScheduledJob
	if !core.ReadJSON(c, &in) || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.ActionID) == "" {
		return fiber.ErrBadRequest
	}

	def, ok := actions.ByID(in.ActionID)
	if !ok {
		return fiber.NewError(400, "Unknown action: "+in.ActionID)
	}
	if !def.ScheduleEligible {
		return fiber.NewError(400, "Action "+in.ActionID+" cannot be scheduled")
	}
	if def.RequiredPermission != "" {
		dec := s.EvaluatePermission(core.Current(c).Username, def.RequiredPermission, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			return fiber.NewError(403, dec.Reason)
		}
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	if in.Params == "" {
		in.Params = "{}"
	}
	var paramMap map[string]string
	if err := json.Unmarshal([]byte(in.Params), &paramMap); err != nil || paramMap == nil {
		return fiber.NewError(400, "Action parameters must be an object with string values")
	}
	if err := actions.ValidateParams(in.ActionID, paramMap); err != nil {
		return err
	}
	nextRun, err := ComputeNextRun(in.ScheduleType, in.ScheduleExpr, in.Timezone, time.Now())
	if err != nil {
		return fiber.NewError(400, err.Error())
	}
	devsJSON, _ := json.Marshal(in.TargetDevices)
	if in.ID > 0 {
		if err := s.DB.Exec(`update scheduled_jobs set name=?, description=?, action_id=?, params=?::jsonb,
			target_group=?, target_devices=?::jsonb, schedule_type=?, schedule_expr=?, timezone=?, max_runs=?,
			next_run_at=?, updated_at=now() where id=?`,
			strings.TrimSpace(in.Name), in.Description, in.ActionID, in.Params,
			in.TargetGroup, string(devsJSON), in.ScheduleType, in.ScheduleExpr, in.Timezone, in.MaxRuns,
			nextRun, in.ID).Error; err != nil {
			return err
		}
	} else {
		if err := s.DB.Raw(`insert into scheduled_jobs(name, description, action_id, params, target_group, target_devices, schedule_type, schedule_expr, timezone, max_runs, status, next_run_at, created_by)
			values(?,?,?,?::jsonb,?,?::jsonb,?,?,?,?,'active',?,?) returning id`,
			strings.TrimSpace(in.Name), in.Description, in.ActionID, in.Params,
			in.TargetGroup, string(devsJSON), in.ScheduleType, in.ScheduleExpr, in.Timezone, in.MaxRuns,
			nextRun, core.Current(c).Username).Scan(&in.ID).Error; err != nil {
			return err
		}
	}
	s.RecordEvent(core.AuditInput{Username: core.Current(c).Username, Action: "schedule.save " + in.Name, Category: "sysmgmt"})
	return c.JSON(in)
}

func (s *Handler) setScheduleStatus(status string) fiber.Handler {
	return func(c fiber.Ctx) error {
		id, err := strconv.ParseInt(c.Params("id"), 10, 64)
		if err != nil {
			return fiber.ErrBadRequest
		}
		if err := core.Changed(s.DB.Exec("update scheduled_jobs set status=?, updated_at=now() where id=?", status, id), fiber.ErrNotFound); err != nil {
			return err
		}
		s.RecordEvent(core.AuditInput{Username: core.Current(c).Username, Action: fmt.Sprintf("schedule.%s id=%d", status, id), Category: "sysmgmt"})
		return c.SendStatus(204)
	}
}

func (s *Handler) runScheduleNow(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var job struct {
		Name, ActionID, TargetGroup, TargetDevices string
	}
	if err := s.DB.Raw("select name, action_id, target_group, target_devices::text as target_devices from scheduled_jobs where id=?", id).Scan(&job).Error; err != nil || job.Name == "" {
		return fiber.ErrNotFound
	}
	go s.executeScheduledJob(id, job.Name, job.ActionID, job.TargetGroup, job.TargetDevices, core.Current(c).Username)
	return c.SendStatus(202)
}

func (s *Handler) deleteSchedule(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	if err := core.Changed(s.DB.Exec("delete from scheduled_jobs where id=?", id), fiber.ErrNotFound); err != nil {
		return err
	}
	s.RecordEvent(core.AuditInput{Username: core.Current(c).Username, Action: fmt.Sprintf("schedule.delete id=%d", id), Category: "sysmgmt"})
	return c.SendStatus(204)
}

func (s *Handler) listScheduleRuns(c fiber.Ctx) error {
	var runs []protocol.ScheduledRun
	q := `select r.id, r.job_id, j.name as job_name,
		to_char(r.started_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS') as started_at,
		coalesce(to_char(r.finished_at at time zone 'UTC', 'YYYY-MM-DD HH24:MI:SS'), '') as finished_at,
		r.status, r.summary, coalesce(r.results::text, '[]') as results
		from scheduled_runs r join scheduled_jobs j on j.id=r.job_id order by r.id desc limit 150`
	if err := s.DB.Raw(q).Scan(&runs).Error; err != nil {
		return err
	}
	if runs == nil {
		runs = []protocol.ScheduledRun{}
	}
	return c.JSON(runs)
}

func (s *Handler) RegisterRoutes(app fiber.Router) {
	app.Get("/schedules", s.listSchedules)
	app.Post("/schedules", s.RequirePerm("operations.bulk"), s.saveSchedule)
	app.Delete("/schedules/:id", s.RequirePerm("operations.bulk"), s.deleteSchedule)
	app.Post("/schedules/:id/pause", s.RequirePerm("operations.bulk"), s.setScheduleStatus("paused"))
	app.Post("/schedules/:id/resume", s.RequirePerm("operations.bulk"), s.setScheduleStatus("active"))
	app.Post("/schedules/:id/run-now", s.RequirePerm("operations.bulk"), s.runScheduleNow)
	app.Get("/schedules/runs", s.listScheduleRuns)
}
