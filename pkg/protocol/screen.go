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
	TileMarker  = 65535
)

type ScreenFrame struct {
	Tiles   bool `json:"tiles,omitempty"`
	MediaV2 bool `json:"media_v2,omitempty"`

	Unavailable   bool      `json:"unavailable,omitempty"`
	Kind          string    `json:"kind"`
	Displays      []Display `json:"displays,omitempty"`
	Display       int       `json:"display,omitempty"`
	Layout        string    `json:"layout,omitempty"`
	FPS           int       `json:"fps,omitempty"`
	Quality       int       `json:"quality,omitempty"`
	Scale         float64   `json:"scale,omitempty"`
	Compression   string    `json:"compression,omitempty"`
	Data          []byte    `json:"data,omitempty"`
	Width         int       `json:"width,omitempty"`
	Height        int       `json:"height,omitempty"`
	Format        string    `json:"format,omitempty"`
	Seq           uint64    `json:"seq,omitempty"`
	Action        string    `json:"action,omitempty"`
	X             float64   `json:"x,omitempty"`
	Y             float64   `json:"y,omitempty"`
	Button        string    `json:"button,omitempty"`
	DeltaX        float64   `json:"dx,omitempty"`
	DeltaY        float64   `json:"dy,omitempty"`
	Key           string    `json:"key,omitempty"`
	Text          string    `json:"text,omitempty"`
	Modifiers     []string  `json:"modifiers,omitempty"`
	SyncClipboard bool      `json:"sync_clipboard,omitempty"`
	Clipboard     string    `json:"clipboard,omitempty"`
	Error         string    `json:"error,omitempty"`
}
