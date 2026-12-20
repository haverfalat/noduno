package protocol

// WindowsTerminalContext describes the account inherited by a newly started
// shell. Session zero is a valid service session, distinct from unknown.
type WindowsTerminalContext struct {
	Account   string
	SessionID *uint32 `json:",omitempty"`
}

type TerminalFrame struct {
	WindowsContext *WindowsTerminalContext `json:",omitempty"`
	Kind           string
	Data           []byte
	Rows, Columns  int
	Exit           int
	Error          string
	User           string    `json:",omitempty"`
	Context        string    `json:",omitempty"` // "agent" or "system"
	Elevated       bool      `json:",omitempty"`
	PID            int32     `json:",omitempty"`
	Processes      []Process `json:",omitempty"`
	Accounts       []string  `json:",omitempty"`
}
