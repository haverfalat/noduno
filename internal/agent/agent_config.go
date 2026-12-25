package agent

import (
	"sync"

	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

var (
	agentCfgMu sync.RWMutex
	agentCfg   = configuration.DefaultAgentConfig()
)

func getAgentConfig() protocol.AgentConfig {
	agentCfgMu.RLock()
	defer agentCfgMu.RUnlock()
	return agentCfg
}

func setAgentConfig(c protocol.AgentConfig) protocol.AgentConfig {
	agentCfgMu.Lock()
	defer agentCfgMu.Unlock()
	if c.HeartbeatSec >= configuration.MinHeartbeatSec && c.HeartbeatSec <= configuration.MaxHeartbeatSec {
		agentCfg.HeartbeatSec = c.HeartbeatSec
	}
	if c.MonitorSec >= configuration.MinMonitorSec && c.MonitorSec <= configuration.MaxMonitorSec {
		agentCfg.MonitorSec = c.MonitorSec
	}
	agentCfg.AllowScreen = c.AllowScreen
	agentCfg.AllowCamera = c.AllowCamera
	agentCfg.AllowAudio = c.AllowAudio
	return agentCfg
}
