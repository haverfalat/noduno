package protocol

const (
	AudioSourceMicrophone = "mic"
	AudioSourceOutput     = "output"
)

type AudioStreamFrame struct {
	Kind       string        `json:"kind"` // "list", "start", "stop", "level", "audio", "config", "error", "talk_start", "talk_data", "talk_stop"
	Inputs     []InputDevice `json:"inputs,omitempty"`
	Outputs    []Output      `json:"outputs,omitempty"`
	Device     string        `json:"device,omitempty"`
	Source     string        `json:"source,omitempty"` // "mic", "output"
	SampleRate int           `json:"sample_rate,omitempty"`
	Channels   int           `json:"channels,omitempty"`
	Quality    string        `json:"quality,omitempty"` // "low", "medium", "high"
	LatencyMs  int           `json:"latency_ms,omitempty"`
	Binary     bool          `json:"binary,omitempty"`
	Level      float64       `json:"level,omitempty"` // 0.0 .. 1.0
	Data       []byte        `json:"data,omitempty"`  // PCM s16le
	Error      string        `json:"error,omitempty"`
}
