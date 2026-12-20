package client

import (
	"net/http"
	"strings"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/transport"
)

// Presence runs for the lifetime of a foreground agent. An empty round trip
// detects network loss even if the operating system never sends a TCP close
// and records live round-trip latency into transport.Global.
func (c Client) Presence() error { return c.PresenceWithStatus(func(bool) {}) }

func (c Client) PresenceWithStatus(status func(bool)) error {
	base, err := c.baseURL()
	if err != nil {
		return err
	}
	endpoint := "ws" + strings.TrimPrefix(base, "http") + "/presence"
	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		TLSClientConfig:  transport.TLSConfig(),
		NetDialContext:   dialWithPinnedFallback,
	}
	hdr := http.Header{
		"Authorization":       {"Bearer " + c.Token},
		transport.ProtoHeader: {transport.ProtoValue},
	}
	conn, res, err := dialer.Dial(endpoint, hdr)
	if err != nil {
		transport.Global.RecordError()
		if res != nil {
			res.Body.Close()
			if res.StatusCode == 401 {
				return Unauthorized
			}
		}
		return err
	}
	defer conn.Close()
	defer status(false)
	conn.SetReadLimit(1)
	for {
		t0 := time.Now()
		deadline := t0.Add(15 * time.Second)
		conn.SetWriteDeadline(deadline)
		if err := conn.WriteMessage(websocket.BinaryMessage, nil); err != nil {
			transport.Global.RecordError()
			return err
		}
		conn.SetReadDeadline(deadline)
		if _, _, err := conn.ReadMessage(); err != nil {
			transport.Global.RecordError()
			return err
		}
		transport.Global.RecordRTT(time.Since(t0))
		status(true)
		time.Sleep(3 * time.Second)
	}
}
