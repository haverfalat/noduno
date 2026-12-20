package protocol

type PermissionDef struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Sensitive   bool   `json:"sensitive,omitempty"`
}

type RoleAssignment struct {
	RoleID    int64  `json:"role_id"`
	RoleName  string `json:"role_name,omitempty"`
	ScopeType string `json:"scope_type"` // "global", "device_group", "device"
	ScopeID   string `json:"scope_id,omitempty"`
}

type IAMAccount struct {
	Username     string           `json:"username"`
	DisplayName  string           `json:"display_name"`
	Email        string           `json:"email"`
	Status       string           `json:"status"` // active, disabled, suspended, pending, expired
	Admin        bool             `json:"admin"`
	Notes        string           `json:"notes"`
	CreatedAt    string           `json:"created_at"`
	LastLogin    string           `json:"last_login,omitempty"`
	LastActivity string           `json:"last_activity,omitempty"`
	ExpiresAt    string           `json:"expires_at,omitempty"`
	Groups            []string           `json:"groups,omitempty"`
	Roles             []RoleAssignment   `json:"roles,omitempty"`
	DirectPermissions []DirectPermission `json:"direct_permissions,omitempty"`
	Sessions          int                `json:"sessions"`
}

type IAMAccountUpdate struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Status      string `json:"status"`
	Notes       string `json:"notes"`
	Admin       *bool  `json:"admin,omitempty"`
}

type AccountGroup struct {
	ID          int64            `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	ParentID    *int64           `json:"parent_id,omitempty"`
	ParentName  string           `json:"parent_name,omitempty"`
	Owner       string           `json:"owner"`
	Members     []string         `json:"members,omitempty"`
	Roles       []RoleAssignment `json:"roles,omitempty"`
	CreatedAt   string           `json:"created_at,omitempty"`
}

type Role struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	System      bool     `json:"system"`
	Permissions []string `json:"permissions"`
}

type PolicyCondition struct {
	DeviceGroup string `json:"device_group,omitempty"`
	OwnerOnly   bool   `json:"owner_only,omitempty"`
	TimeWindow  string `json:"time_window,omitempty"` // e.g. "08:00-18:00" UTC
}

type PolicySubject struct {
	SubjectType string `json:"subject_type"` // "user", "group", "role"
	SubjectID   string `json:"subject_id"`
}

type Policy struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Effect      string          `json:"effect"` // "allow" or "deny"
	Permissions []string        `json:"permissions"`
	ScopeType   string          `json:"scope_type"` // "global", "device_group", "device"
	ScopeID     string          `json:"scope_id,omitempty"`
	Conditions  PolicyCondition `json:"conditions"`
	Priority    int             `json:"priority"`
	Enabled     bool            `json:"enabled"`
	Subjects    []PolicySubject `json:"subjects,omitempty"`
	UpdatedAt   string          `json:"updated_at,omitempty"`
}

type DirectPermission struct {
	Permission string `json:"permission"`
	Effect     string `json:"effect"` // "allow" or "deny"
	ScopeType  string `json:"scope_type"`
	ScopeID    string `json:"scope_id,omitempty"`
}

type EffectiveDecision struct {
	Permission   string   `json:"permission"`
	Allowed      bool     `json:"allowed"`
	Reason       string   `json:"reason"`
	Sources      []string `json:"sources,omitempty"`
	Restrictions []string `json:"restrictions,omitempty"`
	ScopeType    string   `json:"scope_type"`
	ScopeID      string   `json:"scope_id,omitempty"`
}

type SimulateRequest struct {
	Username   string `json:"username"`
	Permission string `json:"permission"`
	ScopeType  string `json:"scope_type"`
	ScopeID    string `json:"scope_id,omitempty"`
}

type BulkAccountRequest struct {
	Usernames []string `json:"usernames"`
	Action    string   `json:"action"` // enable, disable, suspend, add_group, remove_group, assign_role, remove_role, revoke_sessions
	GroupID   int64    `json:"group_id,omitempty"`
	RoleID    int64    `json:"role_id,omitempty"`
	ScopeType string   `json:"scope_type,omitempty"`
	ScopeID   string   `json:"scope_id,omitempty"`
}

type BulkAccountOutcome struct {
	Username string `json:"username"`
	OK       bool   `json:"ok"`
	Message  string `json:"message"`
}
