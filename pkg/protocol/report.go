package protocol

type Report struct {
	Capabilities                         []string
	Graphics, Displays                   []string
	System, Kernel, Model, Processor     string
	Cores                                int
	BootTime                             uint64
	MemoryAvailable, SwapTotal, SwapUsed uint64
	Interfaces                           []Adapter
	Volumes                              []Volume
	Audio                                AudioState
	Metrics                              *LiveMetrics         `json:",omitempty"`
	UserSessions                         []UserSessionInfo    `json:",omitempty"`
	SessionHelper                        *SessionHelperStatus `json:",omitempty"`
	LockState                            *DeviceLockState     `json:",omitempty"`
	DemoActive                           bool                 `json:"demo_active,omitempty"`
	DemoMode                             string               `json:"demo_mode,omitempty"`
	Headless                             bool                 `json:"headless,omitempty"`
	VM                                   *VMInfo              `json:"vm,omitempty"`
}

type VMInfo struct {
	Detected bool     `json:"detected"`
	Vendor   string   `json:"vendor,omitempty"`
	Signals  []string `json:"signals,omitempty"`
}

type UserSessionInfo struct {
	SessionID       uint32 `json:"session_id"`
	Username        string `json:"username"`
	Domain          string `json:"domain,omitempty"`
	Station         string `json:"station,omitempty"`
	State           string `json:"state"`
	Active          bool   `json:"active"`
	HelperConnected bool   `json:"helper_connected"`
}

type SessionHelperStatus struct {
	Mode         string `json:"mode"`
	Connected    bool   `json:"connected"`
	SessionID    uint32 `json:"session_id,omitempty"`
	Username     string `json:"username,omitempty"`
	DesktopReady bool   `json:"desktop_ready"`
	LastError    string `json:"last_error,omitempty"`
}

type LiveMetrics struct {
	CPUPct          float64  `json:"cpu_pct"`
	MemPct          float64  `json:"mem_pct"`
	DiskPct         float64  `json:"disk_pct"`
	NetRxBps        int64    `json:"net_rx_bps"`
	NetTxBps        int64    `json:"net_tx_bps"`
	BatteryPct      int      `json:"battery_pct"`
	BatteryCharging bool     `json:"battery_charging"`
	ACOnline        *bool    `json:"ac_online,omitempty"`
	BatteryWatts    *float64 `json:"battery_watts,omitempty"`
	TempC           float64  `json:"temp_c"`
	UptimeSec       uint64   `json:"uptime_sec"`
	ActiveProcs     int      `json:"active_procs"`
	ConnectedUsers  int      `json:"connected_users"`
}

type Adapter struct {
	Name, Port, Hardware, Flags string
	MTU                         int
	Addresses                   []string
}

type Volume struct {
	Device, Mount, Format string
	Label                 string `json:",omitempty"`
	Total, Used, Free     uint64
}

type AudioState struct {
	Outputs        []Output
	Inputs         []InputDevice
	Enabled        bool
	Message        string
	GlobalPlayback bool `json:",omitempty"`
}

type Output struct {
	ID, Name            string
	Default, Adjustable bool
	Volume              *int
	Muted               bool `json:",omitempty"`
	Mutable             bool `json:",omitempty"`
	Loopback            bool `json:",omitempty"`
}

type InputDevice struct {
	ID, Name   string
	Default    bool
	Available  bool
	SampleRate int
	Channels   int
}

type AudioSetting struct {
	Output  string
	Input   string
	Default bool
	Volume  *int
	Muted   *bool `json:",omitempty"`
}

func (s AudioSetting) ValidFor(audio AudioState) bool {
	if !audio.Enabled {
		return false
	}
	if s.Input != "" && s.Default {
		for _, in := range audio.Inputs {
			if in.ID == s.Input {
				return true
			}
		}
		return false
	}
	if s.Output == "" || (s.Volume == nil && s.Muted == nil && !s.Default) {
		return false
	}
	for _, o := range audio.Outputs {
		if o.ID == s.Output {
			if s.Volume != nil && (!o.Adjustable || o.Volume == nil || *s.Volume < 0 || *s.Volume > 100) {
				return false
			}
			if s.Muted != nil && !o.Mutable {
				return false
			}
			return true
		}
	}
	return false
}

func (d Device) ReportAudio() AudioState {
	if d.Report == nil {
		return AudioState{}
	}
	return d.Report.Audio
}
