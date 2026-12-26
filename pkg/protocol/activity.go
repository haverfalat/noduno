package protocol

type ActivityLogGroup struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
	Size  int64  `json:"size_bytes,omitempty"`
}

type AppActivityEntry struct {
	ID          int64  `json:"id,omitempty"`
	AppName     string `json:"app_name"`
	WindowTitle string `json:"window_title"`
	StartedAt   string `json:"started_at"`
	DurationSec int64  `json:"duration_s"`
	Username    string `json:"username"`
	LogDate     string `json:"log_date,omitempty"`
}

type DiskActivityEntry struct {
	ID        int64  `json:"id,omitempty"`
	EventTime string `json:"event_time"`
	EventType string `json:"event_type"`
	Username  string `json:"username"`
	Path1     string `json:"path1"`
	Path2     string `json:"path2,omitempty"`
	LogDate   string `json:"log_date,omitempty"`
}

type ScreenshotEntry struct {
	ID         int64  `json:"id,omitempty"`
	CapturedAt string `json:"captured_at"`
	SizeBytes  int64  `json:"size_bytes"`
	LogDate    string `json:"log_date,omitempty"`
}

type ScreenshotUpload struct {
	CapturedAt string `json:"captured_at"`
	ImageJPEG  []byte `json:"image_jpeg"`
}

type ActivityTimeline struct {
	At          string              `json:"at"`
	WindowSec   int                 `json:"window_s"`
	Apps        []AppActivityEntry  `json:"apps"`
	Disk        []DiskActivityEntry `json:"disk"`
	Screenshots []ScreenshotEntry   `json:"screenshots"`
}
