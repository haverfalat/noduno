package protocol

type Login struct {
	Username, Password string
}

type Session struct {
	Token string
	Admin bool
}

type Group struct {
	Name   string
	Manage bool
}

type Grant struct {
	Username, Group, Role string
}

type Machine struct {
	Host, OS, Arch string
	CPUs           int
	UID            string
	Username       string
	Memory         uint64
	Version        string
	ProfileID      int64  `json:"profile_id,omitempty"`
	ProfileVersion int    `json:"profile_version,omitempty"`
	InstallID      string `json:"install_id,omitempty"`
}

type Device struct {
	Report *Report `gorm:"serializer:json" json:",omitempty"`
	Machine
	ID              int64
	Group, LastSeen string
	Online          bool
	IP              string
	Manage          bool   `gorm:"-" json:"manage,omitempty"`
	ProfileName     string `gorm:"-" json:"profile_name,omitempty"`
	ConfigUpToDate  bool   `gorm:"-" json:"config_up_to_date,omitempty"`
	Notes           string `json:"notes,omitempty"`
}

type Enrollment struct {
	Token   string
	Group   string
	Version string
}

type Inventory struct {
	Groups   []Group
	Devices  []Device
	Accounts []Account `json:",omitempty"`
	Grants   []Grant   `json:",omitempty"`
}

type Account struct {
	Username string
	Admin    bool
}

type ReleaseInfo struct {
	Kind    string `json:"kind,omitempty"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Updated string `json:"updated"`
}
