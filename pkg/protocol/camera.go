package protocol

type CameraDevice struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type CameraFrame struct {
	MediaV2 bool   `json:"media_v2,omitempty"`
	Seq     uint64 `json:"seq,omitempty"`

	Kind    string         `json:"kind"`
	Devices []CameraDevice `json:"devices,omitempty"`
	Device  string         `json:"device,omitempty"`
	FPS     int            `json:"fps,omitempty"`
	Quality int            `json:"quality,omitempty"`
	Width   int            `json:"width,omitempty"`
	Height  int            `json:"height,omitempty"`
	Format  string         `json:"format,omitempty"`
	Data    []byte         `json:"data,omitempty"`
	Notice  string         `json:"notice,omitempty"`
	Error   string         `json:"error,omitempty"`
}
