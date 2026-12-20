package operations

// State represents the canonical lifecycle state of an operation or target execution.
type State string

const (
	StatePending     State = "pending"
	StateValidating  State = "validating"
	StateQueued      State = "queued"
	StateDispatched  State = "dispatched"
	StateRunning     State = "running"
	StateSucceeded   State = "succeeded"
	StatePartial     State = "partial"
	StateFailed      State = "failed"
	StateTimedOut    State = "timed_out"
	StateCancelled   State = "cancelled"
	StateSkipped     State = "skipped"
	StateUnsupported State = "unsupported"
)

// Label returns a human-readable display label for a canonical operation state.
func (s State) Label() string {
	switch s {
	case StatePending:
		return "Pending"
	case StateValidating:
		return "Validating"
	case StateQueued:
		return "Queued"
	case StateDispatched:
		return "Dispatched"
	case StateRunning:
		return "Running"
	case StateSucceeded:
		return "Succeeded"
	case StatePartial:
		return "Partial"
	case StateFailed:
		return "Failed"
	case StateTimedOut:
		return "Timed out"
	case StateCancelled:
		return "Cancelled"
	case StateSkipped:
		return "Skipped"
	case StateUnsupported:
		return "Unsupported"
	default:
		return string(s)
	}
}

// IsTerminal reports whether the state is a final state.
func (s State) IsTerminal() bool {
	switch s {
	case StateSucceeded, StatePartial, StateFailed, StateTimedOut, StateCancelled, StateSkipped, StateUnsupported:
		return true
	default:
		return false
	}
}

// TargetOutcome is the canonical per-target result structure shared across bulk and scheduled executions.
type TargetOutcome struct {
	DeviceID int64  `json:"device_id"`
	Host     string `json:"host"`
	State    State  `json:"status"`
	Message  string `json:"message,omitempty"`
}

// Counts holds canonical aggregate execution statistics.
type Counts struct {
	Total       int `json:"total"`
	Succeeded   int `json:"succeeded"`
	Failed      int `json:"failed"`
	Running     int `json:"running"`
	Pending     int `json:"pending"`
	Skipped     int `json:"skipped"`
	Unsupported int `json:"unsupported"`
}
