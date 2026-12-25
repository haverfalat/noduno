package protocol

const (
	AudioSourceMicrophone = "mic"
	AudioSourceOutput     = "output"
)

type AudioStreamFrame struct {
	Kind       string        `json:"kind"`
	Inputs     []InputDevice `json:"inputs,omitempty"`
	Outputs    []Output      `json:"outputs,omitempty"`
	Device     string        `json:"device,omitempty"`
	Source     string        `json:"source,omitempty"`
	SampleRate int           `json:"sample_rate,omitempty"`
	Channels   int           `json:"channels,omitempty"`
	Quality    string        `json:"quality,omitempty"`
	LatencyMs  int           `json:"latency_ms,omitempty"`
	Binary     bool          `json:"binary,omitempty"`
	Level      float64       `json:"level,omitempty"`
	Data       []byte        `json:"data,omitempty"`
	Error      string        `json:"error,omitempty"`
}
