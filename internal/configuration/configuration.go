package configuration

import (
	apperrors "noduno/internal/errors"
	"noduno/internal/protocol"
)

// Canonical agent configuration defaults and bounds shared by Agent, API, Actions, and Admin.
const (
	DefaultHeartbeatSec = 5
	MinHeartbeatSec     = 2
	MaxHeartbeatSec     = 120

	DefaultMonitorSec = 30
	MinMonitorSec     = 5
	MaxMonitorSec     = 300

	MaxClipboardBytes = 256 << 10 // 256 KiB
)

// DefaultAgentConfig returns the canonical default AgentConfig.
func DefaultAgentConfig() protocol.AgentConfig {
	return protocol.AgentConfig{
		HeartbeatSec: DefaultHeartbeatSec,
		MonitorSec:   DefaultMonitorSec,
		AllowScreen:  true,
		AllowCamera:  true,
		AllowAudio:   true,
	}
}

// ValidateAgentConfig checks that agent configuration values are within allowed bounds.
func ValidateAgentConfig(c protocol.AgentConfig) error {
	if c.HeartbeatSec < MinHeartbeatSec || c.HeartbeatSec > MaxHeartbeatSec {
		return apperrors.Validation("heartbeat interval must be between %d and %d seconds", MinHeartbeatSec, MaxHeartbeatSec)
	}
	if c.MonitorSec < MinMonitorSec || c.MonitorSec > MaxMonitorSec {
		return apperrors.Validation("monitoring interval must be between %d and %d seconds", MinMonitorSec, MaxMonitorSec)
	}
	return nil
}
