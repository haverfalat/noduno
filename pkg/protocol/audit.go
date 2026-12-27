package protocol

type AuditEvent struct {
	ID          int64  `json:"id"`
	At          string `json:"at"`
	Username    string `json:"username"`
	Device      int64  `json:"device"`
	DeviceHost  string `json:"device_host,omitempty"`
	DeviceGroup string `json:"device_group,omitempty"`
	DeviceIP    string `json:"device_ip,omitempty"`
	Action      string `json:"action"`
	Session     string `json:"session"`
	Result      string `json:"result"`
	Error       string `json:"error,omitempty"`
	Category    string `json:"category,omitempty"`
	Severity    string `json:"severity,omitempty"`
	RequestID   string `json:"request_id,omitempty"`
	TraceID     string `json:"trace_id,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	Metadata    string `json:"metadata,omitempty"`
	RecordHash  string `json:"record_hash,omitempty"`
	PrevHash    string `json:"prev_hash,omitempty"`
}

type ConnectionEvent struct {
	ID        int64  `json:"id"`
	Device    int64  `json:"device"`
	Event     string `json:"event"`
	At        string `json:"at"`
	DurationS int64  `json:"duration_s"`
	Version   string `json:"version"`
	IP        string `json:"ip"`
}

type MetricPoint struct {
	At         string  `json:"at"`
	CPUPct     float64 `json:"cpu_pct"`
	MemPct     float64 `json:"mem_pct"`
	DiskPct    float64 `json:"disk_pct"`
	NetRxBps   int64   `json:"net_rx_bps"`
	NetTxBps   int64   `json:"net_tx_bps"`
	BatteryPct int     `json:"battery_pct"`
	TempC      float64 `json:"temp_c"`
}

type DeviceHistorySummary struct {
	SampleCount     int     `json:"sample_count"`
	CPUAvg          float64 `json:"cpu_avg"`
	CPUMax          float64 `json:"cpu_max"`
	CPUMin          float64 `json:"cpu_min"`
	MemAvg          float64 `json:"mem_avg"`
	MemMax          float64 `json:"mem_max"`
	MemMin          float64 `json:"mem_min"`
	DiskAvg         float64 `json:"disk_avg"`
	DiskMax         float64 `json:"disk_max"`
	NetRxPeak       int64   `json:"net_rx_peak"`
	NetTxPeak       int64   `json:"net_tx_peak"`
	NetRxAvg        float64 `json:"net_rx_avg"`
	NetTxAvg        float64 `json:"net_tx_avg"`
	TempAvg         float64 `json:"temp_avg"`
	TempMax         float64 `json:"temp_max"`
	BattMin         int     `json:"batt_min"`
	BattMax         int     `json:"batt_max"`
	ConnectCount    int     `json:"connect_count"`
	DisconnectCount int     `json:"disconnect_count"`
	TotalOnlineS    int64   `json:"total_online_s"`
	TotalOfflineS   int64   `json:"total_offline_s"`
	LongestOnlineS  int64   `json:"longest_online_s"`
	LongestOfflineS int64   `json:"longest_offline_s"`
}

type DeviceHistory struct {
	Connections []ConnectionEvent    `json:"connections"`
	Metrics     []MetricPoint        `json:"metrics"`
	Summary     DeviceHistorySummary `json:"summary"`
}

type AgentEvent struct {
	Action   string         `json:"action"`
	Category string         `json:"category,omitempty"`
	Severity string         `json:"severity,omitempty"`
	Detail   string         `json:"detail,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}
