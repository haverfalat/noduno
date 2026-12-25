package scheduler

import (
	"encoding/json"
	"fmt"
	"noduno/internal/api/core"
	"time"

	"noduno/pkg/core/actions"
	"noduno/pkg/core/events"
	"noduno/pkg/core/operations"
	"noduno/pkg/core/permissions"
)

func (s *Handler) Start() {
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for range tick.C {
			s.runDueSchedules()
		}
	}()
}

func (s *Handler) runDueSchedules() {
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
	_ = s.DB.Raw(`select id, name, action_id, params::text as params, target_group, target_devices::text as target_devices,
		schedule_type, schedule_expr, timezone, max_runs, run_count, created_by
		from scheduled_jobs where status='active' and next_run_at is not null and next_run_at<=now()`).Scan(&due).Error

	for _, job := range due {
		nextStatus := "active"
		var nextRun *time.Time
		if job.ScheduleType == "once" || (job.MaxRuns > 0 && job.RunCount+1 >= job.MaxRuns) {
			nextStatus = "completed"
		} else if nr, err := ComputeNextRun(job.ScheduleType, job.ScheduleExpr, job.Timezone, time.Now()); err == nil {
			nextRun = nr
		}

		res := s.DB.Exec(`update scheduled_jobs set run_count=run_count+1, last_run_at=now(), status=?, next_run_at=?
			where id=? and status='active' and next_run_at<=now()`, nextStatus, nextRun, job.ID)
		if res.RowsAffected == 0 {
			continue
		}
		go s.executeScheduledJob(job.ID, job.Name, job.ActionID, job.TargetGroup, job.TargetDevices, job.CreatedBy)
	}
}

func (s *Handler) executeScheduledJob(jobID int64, name, actionID, targetGroup, targetDevicesJSON, actor string) {
	var runID int64
	_ = s.DB.Raw("insert into scheduled_runs(job_id, status, summary) values(?, ?, 'Executing...') returning id", jobID, string(operations.StateRunning)).Scan(&runID).Error

	def, ok := actions.ByID(actionID)
	if !ok || !def.ScheduleEligible {
		msg := fmt.Sprintf("Action %s is not eligible for scheduled execution", actionID)
		_ = s.DB.Exec("update scheduled_runs set finished_at=now(), status=?, summary=? where id=?", string(operations.StateFailed), msg, runID).Error
		s.RecordEvent(core.AuditInput{Username: actor, Action: "schedule.run " + name, Result: string(operations.StateFailed), ErrText: msg, Category: events.CatScheduler})
		return
	}

	if actor != "" && def.RequiredPermission != "" {
		dec := s.EvaluatePermission(actor, def.RequiredPermission, permissions.ScopeGlobal, "")
		if !dec.Allowed {
			msg := "Permission revoked before scheduled execution: " + dec.Reason
			_ = s.DB.Exec("update scheduled_runs set finished_at=now(), status=?, summary=? where id=?", string(operations.StateFailed), msg, runID).Error
			s.RecordEvent(core.AuditInput{Username: actor, Action: "schedule.denied " + name, Result: "denied", ErrText: msg, Category: events.CatScheduler, Severity: events.SevWarn})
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
		_ = s.DB.Raw("select id, host from devices where id in ?", ids).Scan(&targets).Error
	} else if targetGroup != "" {
		_ = s.DB.Raw("select id, host from devices where team=?", targetGroup).Scan(&targets).Error
	} else {
		_ = s.DB.Raw("select id, host from devices").Scan(&targets).Error
	}

	eligibleCnt, offlineCnt := 0, 0
	outs := make([]operations.TargetOutcome, 0, len(targets))
	for _, d := range targets {
		if !def.RequireOnline || s.Presence.Online(d.ID) {
			eligibleCnt++
			outs = append(outs, operations.TargetOutcome{
				DeviceID: d.ID, Host: d.Host, State: operations.StateFailed,
				Message: "Scheduled action execution is unavailable",
			})
		} else {
			offlineCnt++
			outs = append(outs, operations.TargetOutcome{DeviceID: d.ID, Host: d.Host, State: operations.StateSkipped, Message: "Device offline"})
		}
	}
	st := operations.StateFailed
	summary := fmt.Sprintf("Action %s could not run: no eligible devices (%d offline)", actionID, offlineCnt)
	if eligibleCnt > 0 {
		summary = fmt.Sprintf("Action %s was not dispatched: scheduled execution is unavailable (%d eligible, %d offline)", actionID, eligibleCnt, offlineCnt)
	}
	raw, _ := json.Marshal(outs)
	_ = s.DB.Exec("update scheduled_runs set finished_at=now(), status=?, summary=?, results=?::jsonb where id=?",
		string(st), summary, string(raw), runID).Error
	s.RecordEvent(core.AuditInput{
		Username: actor, Action: "schedule.run " + name + " (" + actionID + ")", Result: string(st),
		Category: events.CatScheduler, Metadata: map[string]any{"job_id": jobID, "action_id": actionID, "online": eligibleCnt, "offline": offlineCnt},
	})
}
