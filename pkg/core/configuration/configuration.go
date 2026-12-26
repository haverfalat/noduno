package configuration

import (
	apperrors "noduno/pkg/core/errors"
	"noduno/pkg/protocol"
)

const (
	DefaultHeartbeatSec = 5
	MinHeartbeatSec     = 2
	MaxHeartbeatSec     = 120

	DefaultMonitorSec = 30
	MinMonitorSec     = 5
	MaxMonitorSec     = 300

	DefaultAppsMinUsageSec       = 5
	MinAppsMinUsageSec           = 0
	MaxAppsMinUsageSec           = 3600
	DefaultScreenshotIntervalSec = 60
	MinScreenshotIntervalSec     = 10
	MaxScreenshotIntervalSec     = 3600

	MaxClipboardBytes = 256 << 10
)

func DefaultAgentConfig() protocol.AgentConfig {
	return protocol.AgentConfig{
		HeartbeatSec:          DefaultHeartbeatSec,
		MonitorSec:            DefaultMonitorSec,
		AllowScreen:           true,
		AllowCamera:           true,
		AllowAudio:            true,
		AppsLogEnabled:        false,
		AppsMinUsageSec:       DefaultAppsMinUsageSec,
		DiskLogEnabled:        false,
		ScreenshotsEnabled:    false,
		ScreenshotIntervalSec: DefaultScreenshotIntervalSec,
		ScreenshotSkipIdle:    true,
	}
}

func NormalizeAgentConfig(c protocol.AgentConfig) protocol.AgentConfig {
	if c.HeartbeatSec == 0 {
		c.HeartbeatSec = DefaultHeartbeatSec
	}
	if c.MonitorSec == 0 {
		c.MonitorSec = DefaultMonitorSec
	}
	if c.ScreenshotIntervalSec == 0 {
		c.ScreenshotIntervalSec = DefaultScreenshotIntervalSec
	}
	return c
}

func ApplyOverride(base protocol.AgentConfig, ov *protocol.AgentConfigOverride) protocol.AgentConfig {
	eff := NormalizeAgentConfig(base)
	if ov == nil {
		return eff
	}
	if ov.HeartbeatSec != nil {
		eff.HeartbeatSec = *ov.HeartbeatSec
	}
	if ov.MonitorSec != nil {
		eff.MonitorSec = *ov.MonitorSec
	}
	if ov.AllowScreen != nil {
		eff.AllowScreen = *ov.AllowScreen
	}
	if ov.AllowCamera != nil {
		eff.AllowCamera = *ov.AllowCamera
	}
	if ov.AllowAudio != nil {
		eff.AllowAudio = *ov.AllowAudio
	}
	if ov.AppsLogEnabled != nil {
		eff.AppsLogEnabled = *ov.AppsLogEnabled
	}
	if ov.AppsMinUsageSec != nil {
		eff.AppsMinUsageSec = *ov.AppsMinUsageSec
	}
	if ov.DiskLogEnabled != nil {
		eff.DiskLogEnabled = *ov.DiskLogEnabled
	}
	if ov.DiskWatchPaths != nil {
		eff.DiskWatchPaths = append([]string(nil), ov.DiskWatchPaths...)
	}
	if ov.DiskWatchOtherDrives != nil {
		eff.DiskWatchOtherDrives = *ov.DiskWatchOtherDrives
	}
	if ov.DiskWatchAllFiles != nil {
		eff.DiskWatchAllFiles = *ov.DiskWatchAllFiles
	}
	if ov.ScreenshotsEnabled != nil {
		eff.ScreenshotsEnabled = *ov.ScreenshotsEnabled
	}
	if ov.ScreenshotIntervalSec != nil {
		eff.ScreenshotIntervalSec = *ov.ScreenshotIntervalSec
	}
	if ov.ScreenshotSkipIdle != nil {
		eff.ScreenshotSkipIdle = *ov.ScreenshotSkipIdle
	}
	return eff
}

func ResolveEffective(profile *protocol.AgentConfig, ov *protocol.AgentConfigOverride) protocol.AgentConfig {
	base := DefaultAgentConfig()
	if profile != nil {
		base = NormalizeAgentConfig(*profile)
	}
	return ApplyOverride(base, ov)
}

func ValidateAgentConfig(c protocol.AgentConfig) error {
	if c.HeartbeatSec < MinHeartbeatSec || c.HeartbeatSec > MaxHeartbeatSec {
		return apperrors.Validation("heartbeat interval must be between %d and %d seconds", MinHeartbeatSec, MaxHeartbeatSec)
	}
	if c.MonitorSec < MinMonitorSec || c.MonitorSec > MaxMonitorSec {
		return apperrors.Validation("monitoring interval must be between %d and %d seconds", MinMonitorSec, MaxMonitorSec)
	}
	if c.AppsMinUsageSec < MinAppsMinUsageSec || c.AppsMinUsageSec > MaxAppsMinUsageSec {
		return apperrors.Validation("minimum application usage must be between %d and %d seconds", MinAppsMinUsageSec, MaxAppsMinUsageSec)
	}
	if c.ScreenshotIntervalSec != 0 && (c.ScreenshotIntervalSec < MinScreenshotIntervalSec || c.ScreenshotIntervalSec > MaxScreenshotIntervalSec) {
		return apperrors.Validation("screenshot interval must be between %d and %d seconds", MinScreenshotIntervalSec, MaxScreenshotIntervalSec)
	}
	return nil
}
