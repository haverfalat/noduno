package activity

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"noduno/internal/agent/diag"
	"noduno/pkg/client"
	"noduno/pkg/core/configuration"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

type eventFlags struct {
	network   bool
	hardware  bool
	system    bool
	session   bool
	app       bool
	security  bool
	ports     bool
	outbound  bool
	processes bool
	software  bool
	clipboard bool
}

type eventEmitFn func(action, detail, severity string, meta map[string]any)

type eventMonitor struct {
	mu      sync.RWMutex
	client  client.Client
	flags   eventFlags
	bufMu   sync.Mutex
	pending []protocol.AgentEvent
}

func newEventMonitor(c client.Client, cfg protocol.AgentConfig) *eventMonitor {
	em := &eventMonitor{client: c}
	em.Apply(cfg)
	go em.run()
	return em
}

func (e *eventMonitor) Apply(cfg protocol.AgentConfig) {
	e.mu.Lock()
	e.flags = eventFlags{
		network:   configuration.BoolOrDefault(cfg.LogNetworkEvents, true),
		hardware:  configuration.BoolOrDefault(cfg.LogHardwareEvents, true),
		system:    configuration.BoolOrDefault(cfg.LogSystemEvents, true),
		session:   configuration.BoolOrDefault(cfg.LogSessionEvents, true),
		app:       configuration.BoolOrDefault(cfg.LogAppEvents, true),
		security:  configuration.BoolOrDefault(cfg.LogSecurityEvents, true),
		ports:     configuration.BoolOrDefault(cfg.LogPortEvents, true),
		outbound:  configuration.BoolOrDefault(cfg.LogOutboundEvents, true),
		processes: configuration.BoolOrDefault(cfg.LogProcessEvents, true),
		software:  configuration.BoolOrDefault(cfg.LogSoftwareEvents, true),
		clipboard: configuration.BoolOrDefault(cfg.LogClipboardEvents, false),
	}
	e.mu.Unlock()
}

func (e *eventMonitor) currentFlags() eventFlags {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.flags
}

func (e *eventMonitor) emit(action, detail, severity string, meta map[string]any) {
	if severity == "" {
		severity = events.SevInfo
	}
	e.bufMu.Lock()
	e.pending = append(e.pending, protocol.AgentEvent{
		Action:   action,
		Detail:   detail,
		Category: events.CatDeviceActivity,
		Severity: severity,
		Metadata: meta,
	})
	shouldFlush := len(e.pending) >= 40
	e.bufMu.Unlock()
	if shouldFlush {
		e.flush()
	}
}

func (e *eventMonitor) flush() {
	e.bufMu.Lock()
	if len(e.pending) == 0 {
		e.bufMu.Unlock()
		return
	}
	batch := e.pending
	e.pending = nil
	e.bufMu.Unlock()
	for len(batch) > 0 {
		n := min(len(batch), 40)
		diag.PublishOrSpoolEvents(e.client, batch[:n])
		batch = batch[n:]
	}
}

func (e *eventMonitor) run() {
	initFlags := e.currentFlags()
	sysMon := newSystemMonitor(e.emit, initFlags.system)
	checkHardwareBaseline(e.emit, initFlags.hardware, initFlags.system)
	netMon := newNetworkMonitor()
	hwMon := newHardwareMonitor()
	hwExtra := newHardwareExtraMonitor()
	sessMon := newSessionMonitor()
	appMon := newAppMonitor()
	secMon := newSecurityMonitor()
	secExtra := newSecurityExtraMonitor()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	fastTick := time.NewTicker(2 * time.Second)
	defer fastTick.Stop()
	medTick := time.NewTicker(10 * time.Second)
	defer medTick.Stop()
	slowTick := time.NewTicker(30 * time.Second)
	defer slowTick.Stop()
	verySlowTick := time.NewTicker(5 * time.Minute)
	defer verySlowTick.Stop()
	flushTick := time.NewTicker(5 * time.Second)
	defer flushTick.Stop()

	for {
		select {
		case sig := <-sigCh:
			if e.currentFlags().system {
				sysMon.onShutdown(sig.String(), e.emit)
			}
			e.flush()
			return

		case <-flushTick.C:
			e.flush()

		case now := <-fastTick.C:
			fl := e.currentFlags()
			if fl.system {
				sysMon.tickFast(now, e.emit)
			}
			if fl.app {
				appMon.tickFocus(now, e.emit)
			}
			if fl.clipboard {
				sessMon.tickClipboard(e.emit)
			}

		case <-medTick.C:
			fl := e.currentFlags()
			if fl.ports {
				netMon.tickPorts(e.emit)
			}
			if fl.outbound {
				netMon.tickOutbound(e.emit)
			}
			if fl.hardware {
				hwMon.tickFast(e.emit)
			}
			if fl.session {
				sessMon.tickSessions(e.emit)
			}
			if fl.app {
				appMon.tickWindows(e.emit)
			}
			if fl.processes {
				appMon.tickProcesses(e.emit)
			}

		case <-slowTick.C:
			fl := e.currentFlags()
			if fl.network {
				netMon.tickNetwork(e.emit)
			}
			if fl.system {
				sysMon.tickSlow(e.emit)
			}
			if fl.hardware {
				hwMon.tickSlow(e.emit)
				hwExtra.tickSlow(e.emit)
			}
			if fl.security {
				secMon.tickSecurity(e.emit)
			}
			if fl.security || fl.system {
				secExtra.tickAuthAndCrashes(e.emit, fl.security, fl.system)
			}

		case <-verySlowTick.C:
			fl := e.currentFlags()
			if fl.hardware || fl.system {
				checkHardwareBaseline(e.emit, fl.hardware, fl.system)
			}
			if fl.hardware {
				hwExtra.tickVerySlow(e.emit)
			}
			if fl.software {
				appMon.tickSoftware(e.emit)
			}
			if fl.security {
				secMon.tickVerySlow(e.emit)
			}
		}
	}
}
