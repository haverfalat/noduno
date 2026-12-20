package client

import (
	"context"
	"errors"
	"io"
	"net"
	"time"

	"noduno/internal/protocol"
)

// RelayTCP preserves TCP half closes across an admitted port forwarding session.
func (s *Stream) RelayTCP(ctx context.Context, conn *net.TCPConn) error {
	results := make(chan error, 2)
	defer func() {
		conn.Close()
		s.Close()
	}()
	go func() {
		buf := make([]byte, protocol.PortForwardChunkSize)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				if err := s.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "data", Data: buf[:n]}, 30*time.Second); err != nil {
					results <- err
					return
				}
			}
			if err == io.EOF {
				results <- s.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "eof"}, 30*time.Second)
				return
			}
			if err != nil {
				results <- err
				return
			}
		}
	}()
	forward := func() error {
		for {
			var frame protocol.PortForwardFrame
			if err := s.ReadJSON(&frame); err != nil {
				return err
			}
			switch frame.Kind {
			case "eof":
				return conn.CloseWrite()
			case "data":
				if len(frame.Data) == 0 || len(frame.Data) > protocol.PortForwardChunkSize {
					return errors.New("invalid forwarded data length")
				}
				if err := conn.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
					return err
				}
				if _, err := conn.Write(frame.Data); err != nil {
					return err
				}
			default:
				return errors.New("invalid port forwarding frame")
			}
		}
	}
	go func() { results <- forward() }()
	for i := 0; i < 2; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-results:
			if err != nil {
				return err
			}
		}
	}
	return nil
}
