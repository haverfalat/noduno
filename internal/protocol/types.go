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

// Machine is the descriptive payload an agent reports on enrollment. UID is a
// stable, agent-generated identity so a restart reattaches to one device row
// instead of creating a new one.
type Machine struct {
	Host, OS, Arch string
	CPUs           int
	UID            string
	Username       string
	Memory         uint64
	Version        string
}

type Device struct {
	Report *Report `gorm:"serializer:json" json:",omitempty"`
	Machine
	ID              int64
	Group, LastSeen string
	Online          bool
	IP              string
	Manage          bool `gorm:"-" json:"manage,omitempty"`
}

// Enrollment is what the server returns once an agent is trusted. The raw
// device token replaces the one-time code for all later poll/report calls.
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
	Kind    string `json:"kind,omitempty"` // "agent" or "admin"
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Updated string `json:"updated"`
}
