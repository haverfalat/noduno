package client

import (
	"fmt"
	"noduno/internal/protocol"
)

// DirectEligible reports whether a session kind benefits from Direct LAN/P2P data-plane upgrade.
func DirectEligible(kind string) bool {
	return kind == "screen" || kind == "camera" || kind == "audio" || kind == "files"
}

func (c Client) OpenSession(device int64, kind string) (*Stream, error) {
	var ticket protocol.SessionTicket
	if err := c.Do("POST", fmt.Sprintf("%s/devices/%d/sessions", sessionAPI, device), kind, &ticket); err != nil {
		return nil, err
	}
	eligible := DirectEligible(kind)
	stream, err := c.StreamWithDirect("/sessions/"+ticket.ID, eligible)
	if err != nil {
		return nil, err
	}
	if eligible {
		stream.TryDirectUpgrade()
	}
	return stream, nil
}
