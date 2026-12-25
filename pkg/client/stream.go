package client

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fasthttp/websocket"

	"noduno/pkg/transport"
)

type streamSocket interface {
	Close() error
	NextReader() (int, io.Reader, error)
	SetReadDeadline(time.Time) error
	SetReadLimit(int64)
	SetWriteDeadline(time.Time) error
	WriteMessage(int, []byte) error
}

type Stream struct {
	writeMu       sync.Mutex
	mu            sync.Mutex
	closed        bool
	cleanup       []func()
	ndp2          bool
	directCapable bool
	txSeq         atomic.Uint64
	cipher        *transport.SessionCipher
	direct        net.Conn
	directReader  *bufio.Reader
	txScratch     []byte
	route         string
	directRTT     time.Duration
	unread        [][]byte
	Conn          streamSocket
}

func (c Client) Stream(path string) (*Stream, error) {
	return c.StreamWithDirect(path, false)
}

func (s *Stream) Route() string {
	s.mu.Lock()
	r := s.route
	s.mu.Unlock()
	if r == "" {
		return transport.RouteRelay
	}
	return r
}

func (s *Stream) IsDirect() bool {
	s.mu.Lock()
	d := s.direct != nil
	s.mu.Unlock()
	return d
}

func (s *Stream) DirectRTT() time.Duration {
	s.mu.Lock()
	rtt := s.directRTT
	s.mu.Unlock()
	return rtt
}

func (s *Stream) RouteLabel() string {
	s.mu.Lock()
	r := s.route
	rtt := s.directRTT
	direct := s.direct != nil
	s.mu.Unlock()
	if !direct {
		return transport.RouteRelay
	}
	if rtt > 0 {
		return r + " (" + formatRTT(rtt) + ", E2EE)"
	}
	return r + " (E2EE)"
}

func formatRTT(d time.Duration) string {
	ms := float64(d.Microseconds()) / 1000.0
	if ms < 10 {
		return fmt.Sprintf("%.1f ms", ms)
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

func (s *Stream) SetWriteDeadline(t time.Time) error {
	s.mu.Lock()
	d := s.direct
	s.mu.Unlock()
	if d != nil {
		return d.SetWriteDeadline(t)
	}
	return s.Conn.SetWriteDeadline(t)
}

func (s *Stream) SetReadLimit(n int64) { s.Conn.SetReadLimit(n) }

func (s *Stream) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	d := s.direct
	s.mu.Unlock()
	if d != nil {
		return d.SetReadDeadline(t)
	}
	return s.Conn.SetReadDeadline(t)
}

func (s *Stream) writeWireLocked(wire []byte, msgType int) error {
	s.mu.Lock()
	d := s.direct
	s.mu.Unlock()
	if d != nil {
		_, err := d.Write(wire)
		return err
	}
	return s.Conn.WriteMessage(msgType, wire)
}

func (s *Stream) pushUnread(raw []byte) {
	s.mu.Lock()
	s.unread = append(s.unread, raw)
	s.mu.Unlock()
}

func (s *Stream) popUnread() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.unread) == 0 {
		return nil, false
	}
	raw := s.unread[0]
	s.unread = s.unread[1:]
	return raw, true
}

func (s *Stream) readDirectFrame(r io.Reader) ([]byte, error) {
	var header [transport.HeaderSize]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	_, size, err := transport.DecodeHeader(header[:])
	if err != nil {
		return nil, err
	}
	p := make([]byte, transport.HeaderSize+int(size))
	copy(p, header[:])
	if size > 0 {
		if _, err := io.ReadFull(r, p[transport.HeaderSize:]); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (s *Stream) SetCipher(c *transport.SessionCipher) {
	s.mu.Lock()
	s.cipher = c
	s.mu.Unlock()
}

func (s *Stream) WriteJSON(v any) error {

	return s.WriteJSONTimeout(v, 0)
}

func (s *Stream) WriteJSONTimeout(v any, timeout time.Duration) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if timeout > 0 {
		_ = s.SetWriteDeadline(time.Now().Add(timeout))
		defer s.SetWriteDeadline(time.Time{})
	}
	raw, err := json.Marshal(v)
	if err != nil {
		transport.Global.RecordError()
		return err
	}
	if !s.ndp2 {
		transport.Global.RecordTX(len(raw), len(raw), false)
		return s.writeWireLocked(raw, websocket.TextMessage)
	}

	payload, compressed := transport.CompressIfBeneficial(raw)
	flags := transport.FlagJSON
	if compressed {
		flags |= transport.FlagCompressedZstd
	}
	seq := s.txSeq.Add(1)
	s.mu.Lock()
	ciph := s.cipher
	s.mu.Unlock()

	wire, err := transport.EncodeFrame(transport.Frame{
		Version: transport.ProtocolVersion,
		Type:    transport.MsgData,
		Flags:   flags,
		Seq:     seq,
		Payload: payload,
	}, ciph)
	if err != nil {
		transport.Global.RecordError()
		return err
	}
	if err := s.writeWireLocked(wire, websocket.BinaryMessage); err != nil {
		transport.Global.RecordError()
		return err
	}
	transport.Global.RecordTX(len(wire), len(raw), ciph != nil)
	return nil
}

func (s *Stream) ReadJSON(v any) error {
	raw, err := s.readChunkMessage()
	if err != nil {
		return err
	}
	transport.Global.RecordRX(len(raw))

	if transport.IsNDP2(raw) {
		s.mu.Lock()
		ciph := s.cipher
		s.mu.Unlock()
		frame, err := transport.DecodeFrame(raw, ciph)
		if err != nil {
			transport.Global.RecordError()
			return err
		}
		payload := frame.Payload
		if frame.Flags&transport.FlagCompressedZstd != 0 {
			payload, err = transport.Decompress(payload)
			if err != nil {
				transport.Global.RecordError()
				return err
			}
		}
		return json.Unmarshal(payload, v)
	}

	return json.Unmarshal(raw, v)
}

func (s *Stream) AfterClose(cleanup func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cleanup()
		return
	}
	s.cleanup = append(s.cleanup, cleanup)
	s.mu.Unlock()
}

func (s *Stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	direct := s.direct
	callbacks := s.cleanup
	s.cleanup = nil
	s.mu.Unlock()

	var err error
	if direct != nil {
		err = direct.Close()
		transport.Global.RecordDirectClosed()
	} else {
		transport.Global.RecordRelayClosed()
	}
	if s.Conn != nil {
		if wsErr := s.Conn.Close(); err == nil {
			err = wsErr
		}
	}
	transport.Global.SessionClosed()
	for _, callback := range callbacks {
		callback()
	}
	return err
}
