package transport

import (
	"runtime"
	"sync/atomic"
	"time"
)

// Stats is the canonical observable snapshot of the Noduno transport subsystem.
type Stats struct {
	RelayMs           float64 `json:"relay_ms,omitempty"`
	RelayChunks       int64   `json:"relay_chunks,omitempty"`
	ProtocolVersion   uint8   `json:"protocol_version"`
	CipherSuite       string  `json:"cipher_suite"`
	CompressionAlgo   string  `json:"compression_algo"`
	UptimeSec         int64   `json:"uptime_sec"`
	ActiveSessions    int64   `json:"active_sessions"`
	TotalSessions     int64   `json:"total_sessions"`
	BytesTX           int64   `json:"bytes_tx"`
	BytesRX           int64   `json:"bytes_rx"`
	RawBytesTX        int64   `json:"raw_bytes_tx"`
	CompressedBytesTX int64   `json:"compressed_bytes_tx"`
	CompressionPct    float64 `json:"compression_pct"`
	FramesTX          int64   `json:"frames_tx"`
	FramesRX          int64   `json:"frames_rx"`
	EncryptedFrames   int64   `json:"encrypted_frames"`
	FrameErrors       int64   `json:"frame_errors"`
	Reconnects        int64   `json:"reconnects"`
	LastRTTMs         float64 `json:"last_rtt_ms"`
	AvgRTTMs          float64 `json:"avg_rtt_ms"`
	DirectSessions    int64   `json:"direct_sessions,omitempty"`
	RelaySessions     int64   `json:"relay_sessions,omitempty"`
	DirectUpgrades    int64   `json:"direct_upgrades,omitempty"`
	DirectFallbacks   int64   `json:"direct_fallbacks,omitempty"`
	LastDirectRTTMs   float64 `json:"last_direct_rtt_ms,omitempty"`
	MemAllocMB        float64 `json:"mem_alloc_mb"`
	Goroutines        int     `json:"goroutines"`
	NumCPU            int     `json:"num_cpu"`
}

// Metrics tracks real-time transport counters using lock-free atomics.
type Metrics struct {
	relayNS, relayChunks atomic.Int64
	started              time.Time
	activeSessions       atomic.Int64
	totalSessions        atomic.Int64
	bytesTX              atomic.Int64
	bytesRX              atomic.Int64
	rawBytesTX           atomic.Int64
	compressedBytesTX    atomic.Int64
	framesTX             atomic.Int64
	framesRX             atomic.Int64
	encryptedFrames      atomic.Int64
	frameErrors          atomic.Int64
	reconnects           atomic.Int64
	lastRTTMicros        atomic.Int64
	rttSumMicros         atomic.Int64
	rttCount             atomic.Int64
	directSessions       atomic.Int64
	relaySessions        atomic.Int64
	directUpgrades       atomic.Int64
	directFallbacks      atomic.Int64
	lastDirectRTTMicros  atomic.Int64
}

// Global is the process-wide transport metrics collector shared across all connections.
var Global = &Metrics{started: time.Now()}

func (m *Metrics) SessionOpened() {
	m.activeSessions.Add(1)
	m.totalSessions.Add(1)
}

func (m *Metrics) SessionClosed() {
	m.activeSessions.Add(-1)
}

func (m *Metrics) RecordTX(wireBytes, rawBytes int, encrypted bool) {
	m.bytesTX.Add(int64(wireBytes))
	m.rawBytesTX.Add(int64(rawBytes))
	m.compressedBytesTX.Add(int64(wireBytes))
	m.framesTX.Add(1)
	if encrypted {
		m.encryptedFrames.Add(1)
	}
}

func (m *Metrics) RecordRX(wireBytes int) {
	m.bytesRX.Add(int64(wireBytes))
	m.framesRX.Add(1)
}

func (m *Metrics) RecordRelay(d time.Duration) { m.relayNS.Add(int64(d)); m.relayChunks.Add(1) }

func (m *Metrics) RecordError() {
	m.frameErrors.Add(1)
}

func (m *Metrics) RecordReconnect() {
	m.reconnects.Add(1)
}

func (m *Metrics) RecordRTT(d time.Duration) {
	us := d.Microseconds()
	if us < 0 {
		return
	}
	m.lastRTTMicros.Store(us)
	m.rttSumMicros.Add(us)
	m.rttCount.Add(1)
}

func (m *Metrics) RecordDirectUpgrade(rtt time.Duration) {
	m.directSessions.Add(1)
	m.directUpgrades.Add(1)
	if us := rtt.Microseconds(); us >= 0 {
		m.lastDirectRTTMicros.Store(us)
	}
	m.RecordRTT(rtt)
}

func (m *Metrics) RecordDirectClosed() {
	m.directSessions.Add(-1)
}

func (m *Metrics) RecordRelaySession() {
	m.relaySessions.Add(1)
}

func (m *Metrics) RecordRelayClosed() {
	m.relaySessions.Add(-1)
}

func (m *Metrics) RecordDirectFallback() {
	m.directFallbacks.Add(1)
}

// Snapshot captures a point-in-time diagnostic view of transport performance and runtime overhead.
func (m *Metrics) Snapshot() Stats {
	rawTX := m.rawBytesTX.Load()
	wireTX := m.compressedBytesTX.Load()
	var compPct float64
	if rawTX > 0 && wireTX < rawTX {
		compPct = float64(rawTX-wireTX) * 100.0 / float64(rawTX)
	}
	var avgRTT float64
	if cnt := m.rttCount.Load(); cnt > 0 {
		avgRTT = float64(m.rttSumMicros.Load()) / float64(cnt) / 1000.0
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	count := m.relayChunks.Load()
	return Stats{RelayChunks: count, RelayMs: float64(m.relayNS.Load()) / float64(max(1, count)) / 1e6,
		ProtocolVersion:   ProtocolVersion,
		CipherSuite:       CipherSuiteName,
		CompressionAlgo:   CompressionAlgoName,
		UptimeSec:         int64(time.Since(m.started).Seconds()),
		ActiveSessions:    m.activeSessions.Load(),
		TotalSessions:     m.totalSessions.Load(),
		BytesTX:           m.bytesTX.Load(),
		BytesRX:           m.bytesRX.Load(),
		RawBytesTX:        rawTX,
		CompressedBytesTX: wireTX,
		CompressionPct:    compPct,
		FramesTX:          m.framesTX.Load(),
		FramesRX:          m.framesRX.Load(),
		EncryptedFrames:   m.encryptedFrames.Load(),
		FrameErrors:       m.frameErrors.Load(),
		Reconnects:        m.reconnects.Load(),
		LastRTTMs:         float64(m.lastRTTMicros.Load()) / 1000.0,
		AvgRTTMs:          avgRTT,
		DirectSessions:    max(0, m.directSessions.Load()),
		RelaySessions:     max(0, m.relaySessions.Load()),
		DirectUpgrades:    m.directUpgrades.Load(),
		DirectFallbacks:   m.directFallbacks.Load(),
		LastDirectRTTMs:   float64(m.lastDirectRTTMicros.Load()) / 1000.0,
		MemAllocMB:        float64(ms.Alloc) / (1024.0 * 1024.0),
		Goroutines:        runtime.NumGoroutine(),
		NumCPU:            runtime.NumCPU(),
	}
}
