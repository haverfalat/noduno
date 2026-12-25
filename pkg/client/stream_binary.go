package client

import (
	"encoding/binary"
	"encoding/json"
	"time"

	"github.com/fasthttp/websocket"

	"noduno/pkg/transport"
)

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

func (s *Stream) WriteBinaryAck(val uint64, timeout time.Duration) error {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], val)
	if timeout > 0 {
		_ = s.SetWriteDeadline(time.Now().Add(timeout))
		defer s.SetWriteDeadline(time.Time{})
	}
	return s.writeChunk(transport.MsgAck, nil, buf[:])
}

func (s *Stream) readBinaryOrJSON(jsonOut any) ([]byte, bool, error) {
	raw, err := s.readChunkMessage()
	if err != nil {
		return nil, false, err
	}
	transport.Global.RecordRX(len(raw))

	if transport.IsNDP2(raw) {
		s.mu.Lock()
		ciph := s.cipher
		s.mu.Unlock()
		frame, err := transport.DecodeFrame(raw, ciph)
		if err != nil {
			transport.Global.RecordError()
			return nil, false, err
		}
		if frame.Type == transport.MsgStreamChunk && frame.Flags&transport.FlagBinary != 0 {
			return frame.Payload, true, nil
		}
		payload := frame.Payload
		if frame.Flags&transport.FlagCompressedZstd != 0 {
			payload, err = transport.Decompress(payload)
			if err != nil {
				transport.Global.RecordError()
				return nil, false, err
			}
		}
		return nil, false, json.Unmarshal(payload, jsonOut)
	}
	return nil, false, json.Unmarshal(raw, jsonOut)
}

func (s *Stream) ReadAudioOrJSON(jsonOut any) (AudioFrame, bool, error) {
	payload, isBin, err := s.readBinaryOrJSON(jsonOut)
	if err != nil || !isBin {
		return AudioFrame{}, false, err
	}
	af, err := parseAudio(payload)
	return af, true, err
}

func (s *Stream) ReadMediaOrJSON(jsonOut any) (MediaFrame, bool, error) {
	payload, isBin, err := s.readBinaryOrJSON(jsonOut)
	if err != nil || !isBin {
		return MediaFrame{}, false, err
	}
	m, err := parseMedia(payload)
	return m, true, err
}
