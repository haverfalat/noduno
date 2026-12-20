package client

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/transport"
)

type streamSocket interface {
	Close() error
	NextReader() (int, io.Reader, error)
	SetReadDeadline(time.Time) error
	SetReadLimit(int64)
	SetWriteDeadline(time.Time) error
	WriteMessage(int, []byte) error
}

// Stream is a centralized high-performance session stream supporting NDP2 binary framing,
// intelligent Zstandard compression, optional AEAD encryption, seamless Direct LAN/P2P upgrade,
// and backward-compatible JSON fallback.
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

// Route returns the active data-plane route ("Direct LAN", "Direct P2P", or "Relay").
func (s *Stream) Route() string {
	s.mu.Lock()
	r := s.route
	s.mu.Unlock()
	if r == "" {
		return transport.RouteRelay
	}
	return r
}

// IsDirect reports whether this stream has upgraded to a direct peer-to-peer / LAN TCP path.
func (s *Stream) IsDirect() bool {
	s.mu.Lock()
	d := s.direct != nil
	s.mu.Unlock()
	return d
}

// DirectRTT returns the measured handshake RTT on the direct path, or 0 if relayed.
func (s *Stream) DirectRTT() time.Duration {
	s.mu.Lock()
	rtt := s.directRTT
	s.mu.Unlock()
	return rtt
}

// RouteLabel formats a compact badge for UI status bars (e.g. "Direct LAN (0.8 ms, E2EE)" or "Relay").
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

// SetWriteDeadline applies a write deadline to whichever transport (direct TCP or WS) is active.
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

// SetReadDeadline applies a read deadline to whichever transport (direct TCP or WS) is active.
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

// SetCipher attaches an X25519+ChaCha20-Poly1305 session cipher to this stream.
func (s *Stream) SetCipher(c *transport.SessionCipher) {
	s.mu.Lock()
	s.cipher = c
	s.mu.Unlock()
}

// WriteJSON encodes v into a compact NDP2 binary frame with intelligent Zstd compression
// (and AEAD encryption when a SessionCipher is active).
func (s *Stream) WriteJSON(v any) error {
	// Serialize frame sequencing and writes across concurrent session producers.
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

// ReadJSON reads either an NDP2 binary frame (decrypting and decompressing transparently)
// or a legacy plain-JSON WebSocket frame for full backward compatibility.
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
	// Legacy plain-JSON compatibility fallback.
	return json.Unmarshal(raw, v)
}

// MediaFrame is a zero-base64 binary screen/camera frame transported directly inside an NDP2 frame.
type MediaFrame struct {
	Format string // "jpeg" or "png"
	Width  int
	Height int
	Seq    uint64
	Data   []byte

	Started                      int64 // Unix microseconds, zero for legacy frames
	CaptureUS, EncodeUS, Dropped uint32
	Patch                        bool
	X, Y                         int
}

// Extended headers are opt-in. The low bits retain the legacy codec ID.
func (s *Stream) WriteMediaFrame(m MediaFrame) error {
	var hdr [37]byte
	h := hdr[:13]
	h[0] = 1
	if m.Format == "png" {
		h[0] = 2
	}
	if m.Width <= 0 || m.Height <= 0 || m.Width > 65535 || m.Height > 65535 || len(m.Data) == 0 {
		return errors.New("invalid media dimensions or data")
	}
	binary.BigEndian.PutUint16(h[1:], uint16(m.Width))
	binary.BigEndian.PutUint16(h[3:], uint16(m.Height))
	binary.BigEndian.PutUint64(h[5:], m.Seq)
	if m.Started != 0 {
		h = hdr[:]
		h[0] |= 128
		if m.Patch {
			h[0] |= 64
		}
		binary.BigEndian.PutUint64(h[13:], uint64(m.Started))
		binary.BigEndian.PutUint32(h[21:], m.CaptureUS)
		binary.BigEndian.PutUint32(h[25:], m.EncodeUS)
		binary.BigEndian.PutUint32(h[29:], m.Dropped)
		binary.BigEndian.PutUint16(h[33:], uint16(m.X))
		binary.BigEndian.PutUint16(h[35:], uint16(m.Y))
	}
	return s.writeChunk(transport.MsgStreamChunk, h, m.Data)
}

func parseMedia(p []byte) (MediaFrame, error) {
	if len(p) <= 13 || (p[0]&63 != 1 && p[0]&63 != 2) {
		return MediaFrame{}, errors.New("invalid media header")
	}
	m := MediaFrame{Format: "jpeg", Width: int(binary.BigEndian.Uint16(p[1:])), Height: int(binary.BigEndian.Uint16(p[3:])), Seq: binary.BigEndian.Uint64(p[5:]), Data: p[13:]}
	if p[0]&63 == 2 {
		m.Format = "png"
	}
	if p[0]&128 != 0 {
		if len(p) <= 37 {
			return MediaFrame{}, errors.New("truncated media header")
		}
		m.Started = int64(binary.BigEndian.Uint64(p[13:]))
		m.CaptureUS = binary.BigEndian.Uint32(p[21:])
		m.EncodeUS = binary.BigEndian.Uint32(p[25:])
		m.Dropped = binary.BigEndian.Uint32(p[29:])
		m.Patch = p[0]&64 != 0
		m.X = int(binary.BigEndian.Uint16(p[33:]))
		m.Y = int(binary.BigEndian.Uint16(p[35:]))
		m.Data = p[37:]
	}
	return m, nil
}

// Write directly into one reusable wire buffer under writeMu (zero per-frame heap allocations)
// and encrypt in place when a SessionCipher is active.
func (s *Stream) writeChunk(kind byte, header, data []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	n := len(header) + len(data)
	if n > transport.MaxPayloadSize {
		return transport.ErrFrameTooLarge
	}
	s.mu.Lock()
	cipher := s.cipher
	s.mu.Unlock()
	overhead := 0
	if cipher != nil {
		overhead = cipher.Overhead()
	}
	need := transport.HeaderSize + n + overhead
	if cap(s.txScratch) < need {
		s.txScratch = make([]byte, need)
	}
	wire := s.txScratch[:need]
	payload := wire[transport.HeaderSize : transport.HeaderSize+n]
	copy(payload, header)
	copy(payload[len(header):], data)
	f := transport.Frame{Version: transport.ProtocolVersion, Type: kind, Flags: transport.FlagBinary, Seq: s.txSeq.Add(1)}
	sealed, err := transport.SealPrebuiltWire(wire, n, f, cipher)
	if err != nil {
		return err
	}
	if err := s.writeWireLocked(sealed, websocket.BinaryMessage); err != nil {
		transport.Global.RecordError()
		return err
	}
	transport.Global.RecordTX(len(sealed), n, cipher != nil)
	return nil
}

// WriteBinaryAck sends a compact 8-byte binary offset/sequence ACK with zero JSON or allocation overhead.
func (s *Stream) WriteBinaryAck(val uint64, timeout time.Duration) error {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], val)
	if timeout > 0 {
		_ = s.SetWriteDeadline(time.Now().Add(timeout))
		defer s.SetWriteDeadline(time.Time{})
	}
	return s.writeChunk(transport.MsgAck, nil, buf[:])
}

// AudioFrame is a zero-base64 binary PCM audio packet transported directly inside an NDP2 frame.
type AudioFrame struct {
	SampleRate int
	Channels   int
	Seq        uint32
	Timestamp  int64 // Unix microseconds
	Level      float32
	Data       []byte
}

const audioHeaderSize = 25

// WriteAudioFrame sends a compact binary NDP2 audio chunk with zero base64 or JSON overhead.
func (s *Stream) WriteAudioFrame(a AudioFrame) error {
	if a.SampleRate <= 0 || len(a.Data) == 0 {
		return errors.New("invalid audio frame")
	}
	ch := a.Channels
	if ch <= 0 {
		ch = 1
	}
	var hdr [audioHeaderSize]byte
	hdr[0] = 3 // codec 3 = PCM16 little-endian
	binary.BigEndian.PutUint32(hdr[1:5], uint32(a.SampleRate))
	hdr[5] = byte(ch)
	binary.BigEndian.PutUint32(hdr[6:10], a.Seq)
	binary.BigEndian.PutUint64(hdr[10:18], uint64(a.Timestamp))
	binary.BigEndian.PutUint32(hdr[18:22], math.Float32bits(a.Level))
	return s.writeChunk(transport.MsgStreamChunk, hdr[:], a.Data)
}

func parseAudio(p []byte) (AudioFrame, error) {
	if len(p) <= audioHeaderSize || p[0] != 3 {
		return AudioFrame{}, errors.New("invalid audio header")
	}
	return AudioFrame{
		SampleRate: int(binary.BigEndian.Uint32(p[1:5])),
		Channels:   int(p[5]),
		Seq:        binary.BigEndian.Uint32(p[6:10]),
		Timestamp:  int64(binary.BigEndian.Uint64(p[10:18])),
		Level:      math.Float32frombits(binary.BigEndian.Uint32(p[18:22])),
		Data:       p[audioHeaderSize:],
	}, nil
}

// ReadAudioOrJSON reads the next message from the stream. If it is a zero-base64 binary AudioFrame,
// it returns (af, true, nil); otherwise it unmarshals JSON into jsonOut and returns (zero, false, nil).
func (s *Stream) ReadAudioOrJSON(jsonOut any) (AudioFrame, bool, error) {
	raw, err := s.readChunkMessage()
	if err != nil {
		return AudioFrame{}, false, err
	}
	transport.Global.RecordRX(len(raw))

	if transport.IsNDP2(raw) {
		s.mu.Lock()
		ciph := s.cipher
		s.mu.Unlock()
		frame, err := transport.DecodeFrame(raw, ciph)
		if err != nil {
			transport.Global.RecordError()
			return AudioFrame{}, false, err
		}
		if frame.Type == transport.MsgStreamChunk && frame.Flags&transport.FlagBinary != 0 {
			af, err := parseAudio(frame.Payload)
			return af, true, err
		}
		payload := frame.Payload
		if frame.Flags&transport.FlagCompressedZstd != 0 {
			payload, err = transport.Decompress(payload)
			if err != nil {
				transport.Global.RecordError()
				return AudioFrame{}, false, err
			}
		}
		return AudioFrame{}, false, json.Unmarshal(payload, jsonOut)
	}
	return AudioFrame{}, false, json.Unmarshal(raw, jsonOut)
}

// ReadMediaOrJSON reads the next message from the stream. If it is a zero-base64 binary
// MediaFrame, it returns (mf, true, nil); otherwise it unmarshals JSON into jsonOut and returns (zero, false, nil).
func (s *Stream) ReadMediaOrJSON(jsonOut any) (MediaFrame, bool, error) {
	raw, err := s.readChunkMessage()
	if err != nil {
		return MediaFrame{}, false, err
	}
	transport.Global.RecordRX(len(raw))

	if transport.IsNDP2(raw) {
		s.mu.Lock()
		ciph := s.cipher
		s.mu.Unlock()
		frame, err := transport.DecodeFrame(raw, ciph)
		if err != nil {
			transport.Global.RecordError()
			return MediaFrame{}, false, err
		}
		if frame.Type == transport.MsgStreamChunk && frame.Flags&transport.FlagBinary != 0 {
			m, err := parseMedia(frame.Payload)
			return m, true, err
		}
		payload := frame.Payload
		if frame.Flags&transport.FlagCompressedZstd != 0 {
			payload, err = transport.Decompress(payload)
			if err != nil {
				transport.Global.RecordError()
				return MediaFrame{}, false, err
			}
		}
		return MediaFrame{}, false, json.Unmarshal(payload, jsonOut)
	}
	return MediaFrame{}, false, json.Unmarshal(raw, jsonOut)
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
