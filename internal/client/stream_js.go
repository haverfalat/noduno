package client

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/coder/websocket"
	"noduno/internal/transport"
)

const sessionAPI = "/web"

type browserSocket struct {
	conn                        *websocket.Conn
	mu                          sync.Mutex
	readDeadline, writeDeadline time.Time
}

func (c Client) StreamWithDirect(path string, _ bool) (*Stream, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, base+sessionAPI+path, &websocket.DialOptions{
		Subprotocols: []string{transport.ProtoValue},
	})
	if err != nil {
		transport.Global.RecordError()
		return nil, err
	}
	if ws.Subprotocol() != transport.ProtoValue {
		ws.CloseNow()
		return nil, fmt.Errorf("server did not negotiate %s for browser sessions", transport.ProtoValue)
	}
	ws.SetReadLimit(transport.MaxPayloadSize + transport.HeaderSize + 64)
	transport.Global.SessionOpened()
	transport.Global.RecordRelaySession()
	return &Stream{Conn: &browserSocket{conn: ws}, ndp2: true, route: transport.RouteRelay}, nil
}

func (s *browserSocket) SetReadLimit(n int64) { s.conn.SetReadLimit(n) }

func (s *browserSocket) Close() error { return s.conn.CloseNow() }

func (s *browserSocket) SetReadDeadline(deadline time.Time) error {
	s.mu.Lock()
	s.readDeadline = deadline
	s.mu.Unlock()
	return nil
}

func (s *browserSocket) SetWriteDeadline(deadline time.Time) error {
	s.mu.Lock()
	s.writeDeadline = deadline
	s.mu.Unlock()
	return nil
}

func (s *browserSocket) NextReader() (int, io.Reader, error) {
	s.mu.Lock()
	deadline := s.readDeadline
	s.mu.Unlock()
	ctx, cancel := messageContext(deadline)
	defer cancel()
	kind, reader, err := s.conn.Reader(ctx)
	return int(kind), reader, err
}

func (s *browserSocket) WriteMessage(kind int, data []byte) error {
	s.mu.Lock()
	deadline := s.writeDeadline
	s.mu.Unlock()
	ctx, cancel := messageContext(deadline)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageType(kind), data)
}

func messageContext(deadline time.Time) (context.Context, context.CancelFunc) {
	if deadline.IsZero() {
		return context.Background(), func() {}
	}
	return context.WithDeadline(context.Background(), deadline)
}
