package protocol

type ScheduledJob struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description,omitempty"`
	ActionID      string  `json:"action_id"`
	Params        string  `json:"params,omitempty"` // JSON string
	TargetGroup   string  `json:"target_group,omitempty"`
	TargetDevices []int64 `json:"target_devices,omitempty"`
	ScheduleType  string  `json:"schedule_type"` // once, interval, daily, weekly, monthly, cron
	ScheduleExpr  string  `json:"schedule_expr"` // e.g. "30m", "09:00", "2026-12-20T10:00", "0 3 * * *"
	Timezone      string  `json:"timezone"`      // e.g. "UTC", "Europe/Budapest"
	MaxRuns       int     `json:"max_runs,omitempty"`
	RunCount      int     `json:"run_count"`
	Status        string  `json:"status"` // active, paused, completed
	NextRunAt     string  `json:"next_run_at,omitempty"`
	LastRunAt     string  `json:"last_run_at,omitempty"`
	CreatedBy     string  `json:"created_by,omitempty"`
}

type ScheduledRun struct {
	ID         int64  `json:"id"`
	JobID      int64  `json:"job_id"`
	JobName    string `json:"job_name"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	Status     string `json:"status"` // running, succeeded, partial, failed
	Summary    string `json:"summary"`
	Results    string `json:"results,omitempty"`
}

type ExportRequest struct {
	Source    string   `json:"source"` // devices, audit, accounts, roles, policies, schedules, releases, bundle
	Format    string   `json:"format"` // csv, json, jsonl, xlsx, txt, pdf, zip
	Group     string   `json:"group,omitempty"`
	Category  string   `json:"category,omitempty"`
	Severity  string   `json:"severity,omitempty"`
	Query     string   `json:"query,omitempty"`
	Columns   []string `json:"columns,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	Preview   bool     `json:"preview,omitempty"`
}

type ExportRecord struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Format    string `json:"format"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	Rows      int    `json:"rows"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
	Status    string `json:"status"` // completed, failed
	Error     string `json:"error,omitempty"`
}
