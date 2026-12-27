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

func boolPtr(v bool) *bool { return &v }

func BoolOrDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func DefaultAgentConfig() protocol.AgentConfig {
	return protocol.AgentConfig{
		HeartbeatSec:          DefaultHeartbeatSec,
		MonitorSec:            DefaultMonitorSec,
		AllowScreen:           true,
		AllowCamera:           true,
		AllowAudio:            true,
		AllowAudioListen:      boolPtr(true),
		AllowAudioTalk:        boolPtr(true),
		AllowTerminal:         boolPtr(true),
		AllowFiles:            boolPtr(true),
		AllowClipboard:        boolPtr(true),
		AllowRemoteOverride:   boolPtr(true),
		AppsLogEnabled:        false,
		AppsMinUsageSec:       DefaultAppsMinUsageSec,
		DiskLogEnabled:        false,
		ScreenshotsEnabled:    false,
		ScreenshotIntervalSec: DefaultScreenshotIntervalSec,
		ScreenshotSkipIdle:    true,
		LogNetworkEvents:      boolPtr(true),
		LogHardwareEvents:     boolPtr(true),
		LogSystemEvents:       boolPtr(true),
		LogSessionEvents:      boolPtr(true),
		LogAppEvents:          boolPtr(true),
		LogSecurityEvents:     boolPtr(true),
		LogPortEvents:         boolPtr(true),
		LogOutboundEvents:     boolPtr(true),
		LogProcessEvents:      boolPtr(true),
		LogSoftwareEvents:     boolPtr(true),
		LogClipboardEvents:    boolPtr(false),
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
	if c.AllowAudioListen == nil {
		c.AllowAudioListen = boolPtr(c.AllowAudio)
	}
	if c.AllowAudioTalk == nil {
		c.AllowAudioTalk = boolPtr(c.AllowAudio)
	}
	if c.AllowTerminal == nil {
		c.AllowTerminal = boolPtr(true)
	}
	if c.AllowFiles == nil {
		c.AllowFiles = boolPtr(true)
	}
	if c.AllowClipboard == nil {
		c.AllowClipboard = boolPtr(true)
	}
	if c.AllowRemoteOverride == nil {
		c.AllowRemoteOverride = boolPtr(true)
	}
	if c.LogNetworkEvents == nil {
		c.LogNetworkEvents = boolPtr(true)
	}
	if c.LogHardwareEvents == nil {
		c.LogHardwareEvents = boolPtr(true)
	}
	if c.LogSystemEvents == nil {
		c.LogSystemEvents = boolPtr(true)
	}
	if c.LogSessionEvents == nil {
		c.LogSessionEvents = boolPtr(true)
	}
	if c.LogAppEvents == nil {
		c.LogAppEvents = boolPtr(true)
	}
	if c.LogSecurityEvents == nil {
		c.LogSecurityEvents = boolPtr(true)
	}
	if c.LogPortEvents == nil {
		c.LogPortEvents = boolPtr(true)
	}
	if c.LogOutboundEvents == nil {
		c.LogOutboundEvents = boolPtr(true)
	}
	if c.LogProcessEvents == nil {
		c.LogProcessEvents = boolPtr(true)
	}
	if c.LogSoftwareEvents == nil {
		c.LogSoftwareEvents = boolPtr(true)
	}
	if c.LogClipboardEvents == nil {
		c.LogClipboardEvents = boolPtr(false)
	}
	c.AllowAudio = BoolOrDefault(c.AllowAudioListen, true) || BoolOrDefault(c.AllowAudioTalk, true)
	return c
}

func ApplyOverride(base protocol.AgentConfig, ov *protocol.AgentConfigOverride) protocol.AgentConfig {
	eff := NormalizeAgentConfig(base)
	if ov == nil || !BoolOrDefault(eff.AllowRemoteOverride, true) {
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
	if ov.AllowAudioListen != nil {
		eff.AllowAudioListen = boolPtr(*ov.AllowAudioListen)
	}
	if ov.AllowAudioTalk != nil {
		eff.AllowAudioTalk = boolPtr(*ov.AllowAudioTalk)
	}
	if ov.AllowTerminal != nil {
		eff.AllowTerminal = boolPtr(*ov.AllowTerminal)
	}
	if ov.AllowFiles != nil {
		eff.AllowFiles = boolPtr(*ov.AllowFiles)
	}
	if ov.AllowClipboard != nil {
		eff.AllowClipboard = boolPtr(*ov.AllowClipboard)
	}
	if ov.AllowRemoteOverride != nil {
		eff.AllowRemoteOverride = boolPtr(*ov.AllowRemoteOverride)
	}
	eff.AllowAudio = BoolOrDefault(eff.AllowAudioListen, true) || BoolOrDefault(eff.AllowAudioTalk, true)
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
	if ov.LogNetworkEvents != nil {
		eff.LogNetworkEvents = boolPtr(*ov.LogNetworkEvents)
	}
	if ov.LogHardwareEvents != nil {
		eff.LogHardwareEvents = boolPtr(*ov.LogHardwareEvents)
	}
	if ov.LogSystemEvents != nil {
		eff.LogSystemEvents = boolPtr(*ov.LogSystemEvents)
	}
	if ov.LogSessionEvents != nil {
		eff.LogSessionEvents = boolPtr(*ov.LogSessionEvents)
	}
	if ov.LogAppEvents != nil {
		eff.LogAppEvents = boolPtr(*ov.LogAppEvents)
	}
	if ov.LogSecurityEvents != nil {
		eff.LogSecurityEvents = boolPtr(*ov.LogSecurityEvents)
	}
	if ov.LogPortEvents != nil {
		eff.LogPortEvents = boolPtr(*ov.LogPortEvents)
	}
	if ov.LogOutboundEvents != nil {
		eff.LogOutboundEvents = boolPtr(*ov.LogOutboundEvents)
	}
	if ov.LogProcessEvents != nil {
		eff.LogProcessEvents = boolPtr(*ov.LogProcessEvents)
	}
	if ov.LogSoftwareEvents != nil {
		eff.LogSoftwareEvents = boolPtr(*ov.LogSoftwareEvents)
	}
	if ov.LogClipboardEvents != nil {
		eff.LogClipboardEvents = boolPtr(*ov.LogClipboardEvents)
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
