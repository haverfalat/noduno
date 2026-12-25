package protocol

type ScheduledJob struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description,omitempty"`
	ActionID      string  `json:"action_id"`
	Params        string  `json:"params,omitempty"`
	TargetGroup   string  `json:"target_group,omitempty"`
	TargetDevices []int64 `json:"target_devices,omitempty"`
	ScheduleType  string  `json:"schedule_type"`
	ScheduleExpr  string  `json:"schedule_expr"`
	Timezone      string  `json:"timezone"`
	MaxRuns       int     `json:"max_runs,omitempty"`
	RunCount      int     `json:"run_count"`
	Status        string  `json:"status"`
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
	Status     string `json:"status"`
	Summary    string `json:"summary"`
	Results    string `json:"results,omitempty"`
}

type ExportRequest struct {
	Source   string   `json:"source"`
	Format   string   `json:"format"`
	Group    string   `json:"group,omitempty"`
	Category string   `json:"category,omitempty"`
	Severity string   `json:"severity,omitempty"`
	Query    string   `json:"query,omitempty"`
	Columns  []string `json:"columns,omitempty"`
	Limit    int      `json:"limit,omitempty"`
	Preview  bool     `json:"preview,omitempty"`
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
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}
