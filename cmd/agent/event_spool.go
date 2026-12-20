package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

const (
	maxSpoolEvents   = 5000
	flushBatchLimit  = 80
)

var eventSpoolMu sync.Mutex

func eventSpoolPath() string {
	if runtime.GOOS == "windows" {
		base := os.Getenv("ProgramData")
		if base == "" {
			base = os.TempDir()
		}
		return filepath.Join(base, "Noduno", "events_spool.jsonl")
	}
	if os.Geteuid() == 0 {
		return "/var/lib/noduno/events_spool.jsonl"
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "noduno", "events_spool.jsonl")
	}
	return filepath.Join(os.TempDir(), "noduno_events_spool.jsonl")
}

// publishOrSpoolEvents sends new events (plus any previously spooled offline events)
// to POST /agent/events, deleting local spooled logs only after the server confirms receipt.
func publishOrSpoolEvents(c client.Client, newEvents []protocol.AgentEvent) {
	eventSpoolMu.Lock()
	defer eventSpoolMu.Unlock()

	spooled := readSpoolLocked()
	if len(newEvents) > 0 {
		now := time.Now().UTC().Format(time.RFC3339)
		for i := range newEvents {
			if newEvents[i].Metadata == nil {
				newEvents[i].Metadata = map[string]any{}
			}
			if _, ok := newEvents[i].Metadata["collected_at"]; !ok {
				newEvents[i].Metadata["collected_at"] = now
			}
		}
		spooled = append(spooled, newEvents...)
		if len(spooled) > maxSpoolEvents {
			spooled = spooled[len(spooled)-maxSpoolEvents:]
		}
	}
	if len(spooled) == 0 {
		return
	}

	// Drain in bounded batches; keep unsent events on disk if offline.
	for len(spooled) > 0 {
		n := len(spooled)
		if n > flushBatchLimit {
			n = flushBatchLimit
		}
		chunk := spooled[:n]
		if err := c.Do("POST", "/agent/events", chunk, nil); err != nil {
			// Still offline or unreachable: persist remaining events locally.
			writeSpoolLocked(spooled)
			return
		}
		spooled = spooled[n:]
	}
	// All events published and acknowledged: delete local spool file.
	_ = os.Remove(eventSpoolPath())
}

func readSpoolLocked() []protocol.AgentEvent {
	p := eventSpoolPath()
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []protocol.AgentEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev protocol.AgentEvent
		if json.Unmarshal(line, &ev) == nil && ev.Action != "" {
			out = append(out, ev)
		}
	}
	return out
}

func writeSpoolLocked(evs []protocol.AgentEvent) {
	p := eventSpoolPath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return
	}
	bw := bufio.NewWriter(f)
	for _, ev := range evs {
		if b, err := json.Marshal(ev); err == nil {
			_, _ = bw.Write(b)
			_ = bw.WriteByte('\n')
		}
	}
	_ = bw.Flush()
	_ = f.Close()
	_ = os.Rename(tmp, p)
}
