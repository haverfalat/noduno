package diag

import (
	"time"

	"noduno/internal/agent/spool"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

const (
	maxSpoolEvents  = 5000
	flushBatchLimit = 80
)

var agentEventSpool = spool.New[protocol.AgentEvent](spool.DefaultAgentEventPath(), maxSpoolEvents)

func PublishOrSpoolEvents(c client.Client, newEvents []protocol.AgentEvent) {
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
		_ = agentEventSpool.Enqueue(newEvents)
	}
	_ = agentEventSpool.Flush(flushBatchLimit, func(batch []protocol.AgentEvent) error {
		return c.Do("POST", "/agent/events", batch, nil)
	})
}
