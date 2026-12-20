package protocol

type Display struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	X         int    `json:"x,omitempty"`
	Y         int    `json:"y,omitempty"`
	RefreshHz int    `json:"refresh_hz,omitempty"`
	Primary   bool   `json:"primary"`
	Connected bool   `json:"connected,omitempty"`
}

const (
	TileSide    = 64
	TileColumns = 16
	TileMarker  = 65535 // reserved patch X for negotiated tile groups
)

type ScreenFrame struct {
	Tiles   bool `json:"tiles,omitempty"`
	MediaV2 bool `json:"media_v2,omitempty"`

	Unavailable   bool      `json:"unavailable,omitempty"`
	Kind          string    `json:"kind"` // "displays", "config", "frame", "mouse", "key", "scroll", "clipboard", "error"
	Displays      []Display `json:"displays,omitempty"`
	Display       int       `json:"display,omitempty"`
	Layout        string    `json:"layout,omitempty"` // "single", "side_by_side", "stacked", "grid"
	FPS           int       `json:"fps,omitempty"`
	Quality       int       `json:"quality,omitempty"`     // 1-100
	Scale         float64   `json:"scale,omitempty"`       // 0.25-1.0
	Compression   string    `json:"compression,omitempty"` // "jpeg", "png"
	Data          []byte    `json:"data,omitempty"`
	Width         int       `json:"width,omitempty"`
	Height        int       `json:"height,omitempty"`
	Format        string    `json:"format,omitempty"` // "jpeg", "png"
	Seq           uint64    `json:"seq,omitempty"`
	Action        string    `json:"action,omitempty"` // "move", "down", "up", "click", "dblclick", "char", "key_down", "key_up"
	X             float64   `json:"x,omitempty"`      // normalized 0..1
	Y             float64   `json:"y,omitempty"`      // normalized 0..1
	Button        string    `json:"button,omitempty"` // "left", "right", "middle"
	DeltaX        float64   `json:"dx,omitempty"`
	DeltaY        float64   `json:"dy,omitempty"`
	Key           string    `json:"key,omitempty"`
	Text          string    `json:"text,omitempty"`
	Modifiers     []string  `json:"modifiers,omitempty"`
	SyncClipboard bool      `json:"sync_clipboard,omitempty"`
	Clipboard     string    `json:"clipboard,omitempty"`
	Error         string    `json:"error,omitempty"`
}
