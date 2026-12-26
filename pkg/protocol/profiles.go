package protocol

type AgentProfile struct {
	ID          int64       `json:"id"`
	GroupName   string      `json:"group_name"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Version     int         `json:"version"`
	Settings    AgentConfig `json:"settings"`
	DeviceCount int         `json:"device_count"`
	CreatedBy   string      `json:"created_by,omitempty"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
	DeletedAt   string      `json:"deleted_at,omitempty"`
}

type AgentProfileRevision struct {
	ProfileID int64       `json:"profile_id"`
	Version   int         `json:"version"`
	Settings  AgentConfig `json:"settings"`
	Note      string      `json:"note,omitempty"`
	CreatedBy string      `json:"created_by,omitempty"`
	CreatedAt string      `json:"created_at"`
}

type AgentProfileDevice struct {
	ID             int64  `json:"id"`
	Host           string `json:"host"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Online         bool   `json:"online"`
	ProfileVersion int    `json:"profile_version"`
	UpToDate       bool   `json:"up_to_date"`
	SyncStatus     string `json:"sync_status"`
	LastSeen       string `json:"last_seen"`
}

type AgentProfileDetail struct {
	Profile   AgentProfile           `json:"profile"`
	Revisions []AgentProfileRevision `json:"revisions"`
	Devices   []AgentProfileDevice   `json:"devices"`
}

type AgentProfileRequest struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Note        string      `json:"note,omitempty"`
	Settings    AgentConfig `json:"settings"`
}

type ApplyProfileRequest struct {
	OnlyOutdated bool `json:"only_outdated,omitempty"`
}

type DeviceConfigState struct {
	DeviceID        int64                `json:"device_id"`
	GroupName       string               `json:"group_name"`
	InstallID       string               `json:"install_id,omitempty"`
	ProfileID       int64                `json:"profile_id,omitempty"`
	ProfileName     string               `json:"profile_name,omitempty"`
	ProfileVersion  int                  `json:"profile_version,omitempty"`
	LatestVersion   int                  `json:"latest_version,omitempty"`
	UpToDate        bool                 `json:"up_to_date"`
	ProfileDeleted  bool                 `json:"profile_deleted,omitempty"`
	ProfileSettings *AgentConfig         `json:"profile_settings,omitempty"`
	Overrides       *AgentConfigOverride `json:"overrides,omitempty"`
	Effective       AgentConfig          `json:"effective"`
	Applied         *AgentConfig         `json:"applied,omitempty"`
	SyncStatus      string               `json:"sync_status"`
	SyncError       string               `json:"sync_error,omitempty"`
	SyncedAt        string               `json:"synced_at,omitempty"`
}

type DeviceConfigUpdate struct {
	Overrides *AgentConfigOverride `json:"overrides"`
}

type DeviceApplyProfileRequest struct {
	ProfileID int64 `json:"profile_id"`
}

type AgentConfigSync struct {
	NeedsAck       bool        `json:"needs_ack,omitempty"`
	ProfileID      int64       `json:"profile_id,omitempty"`
	ProfileVersion int         `json:"profile_version,omitempty"`
	RevisionHash   string      `json:"revision_hash"`
	Effective      AgentConfig `json:"effective"`
}

type AgentConfigAck struct {
	ProfileID      int64       `json:"profile_id,omitempty"`
	ProfileVersion int         `json:"profile_version,omitempty"`
	Status         string      `json:"status"`
	Error          string      `json:"error,omitempty"`
	Applied        AgentConfig `json:"applied"`
}
