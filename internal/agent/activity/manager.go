package activity

import (
	"log"
	"sync"
	"time"

	"noduno/pkg/client"
	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

type Manager struct {
	mu      sync.RWMutex
	client  client.Client
	cfg     protocol.AgentConfig
	hash    string
	profID  int64
	profVer int
	locked  bool
	apps    *appLogger
	disk    *diskLogger
	shots   *screenshotLogger
	events  *eventMonitor
}

func Start(c client.Client, profileID int64, profileVersion int) *Manager {
	def := configuration.DefaultAgentConfig()
	m := &Manager{
		client:  c,
		cfg:     def,
		profID:  profileID,
		profVer: profileVersion,
		apps:    newAppLogger(c),
		disk:    newDiskLogger(c),
		shots:   newScreenshotLogger(c),
		events:  newEventMonitor(c, def),
	}
	go m.syncLoop()
	return m
}

func (m *Manager) syncLoop() {
	m.syncOnce()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for range tick.C {
		m.syncOnce()
	}
}

func (m *Manager) syncOnce() {
	var syncResp protocol.AgentConfigSync
	if err := m.client.Do("GET", "/agent/config", nil, &syncResp); err != nil {
		return
	}
	next := configuration.NormalizeAgentConfig(syncResp.Effective)
	if err := configuration.ValidateAgentConfig(next); err != nil {
		_ = m.client.Do("POST", "/agent/config/ack", protocol.AgentConfigAck{
			ProfileID:      syncResp.ProfileID,
			ProfileVersion: syncResp.ProfileVersion,
			Status:         "error",
			Error:          err.Error(),
			Applied:        m.current(),
		}, nil)
		return
	}

	m.mu.Lock()
	if m.locked {
		m.mu.Unlock()
		return
	}
	changed := m.hash != syncResp.RevisionHash || m.profID != syncResp.ProfileID || m.profVer != syncResp.ProfileVersion
	m.cfg = next
	m.hash = syncResp.RevisionHash
	m.profID = syncResp.ProfileID
	m.profVer = syncResp.ProfileVersion
	if !configuration.BoolOrDefault(next.AllowRemoteOverride, true) {
		m.locked = true
	}
	m.mu.Unlock()

	if !changed && !syncResp.NeedsAck {
		return
	}
	if changed {
		log.Printf("Applying agent config (profile=%d v%d apps=%v disk=%v shots=%v)",
			syncResp.ProfileID, syncResp.ProfileVersion, next.AppsLogEnabled, next.DiskLogEnabled, next.ScreenshotsEnabled)

		m.apps.Apply(next.AppsLogEnabled, next.AppsMinUsageSec)
		m.disk.Apply(next.DiskLogEnabled, next.DiskWatchPaths, next.DiskWatchOtherDrives, next.DiskWatchAllFiles)
		m.shots.Apply(next.ScreenshotsEnabled, next.ScreenshotIntervalSec, next.ScreenshotSkipIdle)
		m.events.Apply(next)
	}
	if err := m.client.Do("POST", "/agent/config/ack", protocol.AgentConfigAck{
		ProfileID:      syncResp.ProfileID,
		ProfileVersion: syncResp.ProfileVersion,
		Status:         "synced",
		Applied:        next,
	}, nil); err != nil {
		m.mu.Lock()
		m.hash = ""
		m.mu.Unlock()
	}
}

func (m *Manager) current() protocol.AgentConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}
