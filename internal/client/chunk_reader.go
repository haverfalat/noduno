package client

import (
	"io"
	"noduno/internal/transport"
)

// Read a complete message into its declared size without io.ReadAll's
// repeated reallocations. Legacy text messages still have the WS read limit.
// Supports buffered unread frames (used during backward-compatible direct upgrade)
// and direct TCP NDP2 framing when upgraded.
func (s *Stream) readChunkMessage() ([]byte, error) {
	if raw, ok := s.popUnread(); ok {
		return raw, nil
	}
	s.mu.Lock()
	direct := s.direct
	dr := s.directReader
	s.mu.Unlock()
	if direct != nil {
		if dr != nil {
			return s.readDirectFrame(dr)
		}
		return s.readDirectFrame(direct)
	}
	_, r, err := s.Conn.NextReader()
	if err != nil {
		return nil, err
	}
	var header [transport.HeaderSize]byte
	n, err := io.ReadFull(r, header[:])
	if err == io.ErrUnexpectedEOF {
		return header[:n], nil
	}
	if err != nil {
		return nil, err
	}
	if !transport.IsNDP2(header[:]) {
		tail, err := io.ReadAll(r)
		return append(header[:], tail...), err
	}
	_, size, err := transport.DecodeHeader(header[:])
	if err != nil {
		return nil, err
	}
	p := make([]byte, transport.HeaderSize+int(size))
	copy(p, header[:])
	if _, err = io.ReadFull(r, p[transport.HeaderSize:]); err != nil {
		return nil, err
	}
	if _, err = io.ReadFull(r, header[:1]); err != io.EOF {
		return nil, transport.ErrLengthMismatch
	}
	return p, nil
}
