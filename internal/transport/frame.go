package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	// Magic0 and Magic1 identify Noduno Data Protocol v2 binary frames.
	Magic0 byte = 'N'
	Magic1 byte = 'D'

	// ProtocolVersion is the current binary wire protocol version.
	ProtocolVersion uint8 = 2

	// HeaderSize is the fixed 24-byte binary frame header.
	// Layout:
	//   [0..1]   Magic ("ND")
	//   [2]      Version (2)
	//   [3]      MsgType
	//   [4]      Flags (encrypted, zstd, binary, json, eof)
	//   [5]      ErrCode (0 = ok)
	//   [6..9]   MsgID (uint32, request/response correlation)
	//   [10..17] Seq (uint64, monotonic sequence for replay protection)
	//   [18..21] PayloadLen (uint32, length of payload bytes following header)
	//   [22..23] Reserved / HeaderExt (uint16)
	HeaderSize = 24

	// MaxPayloadSize caps individual frames to prevent memory exhaustion (16 MiB).
	MaxPayloadSize = 16 << 20

	// ProtoHeader is the HTTP/WebSocket negotiation header for NDP2.
	ProtoHeader  = "X-Noduno-Proto"
	ProtoValue   = "ndp2"
	DirectHeader = "X-Noduno-Direct"
	DirectValue  = "1"
)

// Message types in the NDP2 binary protocol.
const (
	MsgData        uint8 = 1
	MsgControl     uint8 = 2
	MsgPing        uint8 = 3
	MsgPong        uint8 = 4
	MsgError       uint8 = 5
	MsgHandshake   uint8 = 6
	MsgAck         uint8 = 7
	MsgStreamChunk uint8 = 8
	MsgFileChunk   uint8 = 9
)

// Frame flags bitmask.
const (
	FlagEncrypted      uint8 = 1 << 0
	FlagCompressedZstd uint8 = 1 << 1
	FlagBinary         uint8 = 1 << 2
	FlagJSON           uint8 = 1 << 3
	FlagEOF            uint8 = 1 << 4
)

var (
	ErrInvalidMagic   = errors.New("transport: invalid frame magic")
	ErrUnsupportedVer = errors.New("transport: unsupported protocol version")
	ErrFrameTooShort  = errors.New("transport: frame shorter than header")
	ErrFrameTooLarge  = errors.New("transport: payload exceeds maximum frame size")
	ErrLengthMismatch = errors.New("transport: payload length mismatch")
)

// Frame represents a decoded NDP2 binary protocol frame.
type Frame struct {
	Version uint8
	Type    uint8
	Flags   uint8
	ErrCode uint8
	MsgID   uint32
	Seq     uint64
	Payload []byte
}

// IsNDP2 reports whether raw bytes begin with a valid NDP2 frame header.
func IsNDP2(raw []byte) bool {
	return len(raw) >= HeaderSize && raw[0] == Magic0 && raw[1] == Magic1 && raw[2] == ProtocolVersion
}

// EncodeHeader writes the 24-byte NDP2 header into dst (must be >= HeaderSize).
func EncodeHeader(dst []byte, f Frame) {
	EncodeHeaderLen(dst, f, len(f.Payload))
}

// EncodeHeaderLen writes the 24-byte NDP2 header into dst with an explicit payload length,
// avoiding dummy slice allocations when encrypting in place.
func EncodeHeaderLen(dst []byte, f Frame, payloadLen int) {
	dst[0] = Magic0
	dst[1] = Magic1
	v := f.Version
	if v == 0 {
		v = ProtocolVersion
	}
	dst[2] = v
	dst[3] = f.Type
	dst[4] = f.Flags
	dst[5] = f.ErrCode
	binary.BigEndian.PutUint32(dst[6:10], f.MsgID)
	binary.BigEndian.PutUint64(dst[10:18], f.Seq)
	binary.BigEndian.PutUint32(dst[18:22], uint32(payloadLen))
	binary.BigEndian.PutUint16(dst[22:24], 0)
}

// DecodeHeader parses a 24-byte NDP2 header and returns the frame metadata and declared payload length.
func DecodeHeader(raw []byte) (Frame, uint32, error) {
	if len(raw) < HeaderSize {
		return Frame{}, 0, ErrFrameTooShort
	}
	if raw[0] != Magic0 || raw[1] != Magic1 {
		return Frame{}, 0, ErrInvalidMagic
	}
	if raw[2] != ProtocolVersion {
		return Frame{}, 0, fmt.Errorf("%w: %d", ErrUnsupportedVer, raw[2])
	}
	n := binary.BigEndian.Uint32(raw[18:22])
	if n > MaxPayloadSize {
		return Frame{}, 0, fmt.Errorf("%w: %d > %d", ErrFrameTooLarge, n, MaxPayloadSize)
	}
	return Frame{
		Version: raw[2],
		Type:    raw[3],
		Flags:   raw[4],
		ErrCode: raw[5],
		MsgID:   binary.BigEndian.Uint32(raw[6:10]),
		Seq:     binary.BigEndian.Uint64(raw[10:18]),
	}, n, nil
}

// EncodeFrame serializes a Frame into a single contiguous byte slice (header + payload) with a single allocation.
// If cipher is non-nil, the payload is AEAD-encrypted in place with the header bound as AAD.
func EncodeFrame(f Frame, cipher *SessionCipher) ([]byte, error) {
	if len(f.Payload) > MaxPayloadSize {
		return nil, ErrFrameTooLarge
	}
	if cipher != nil {
		f.Flags |= FlagEncrypted
		encLen := len(f.Payload) + cipher.Overhead()
		if encLen > MaxPayloadSize {
			return nil, ErrFrameTooLarge
		}
		out := make([]byte, HeaderSize+len(f.Payload), HeaderSize+encLen)
		EncodeHeaderLen(out[:HeaderSize], f, encLen)
		copy(out[HeaderSize:], f.Payload)
		sealed, err := cipher.SealTo(out[HeaderSize:HeaderSize], f.Seq, out[HeaderSize:HeaderSize+len(f.Payload)], out[:HeaderSize])
		if err != nil {
			return nil, err
		}
		return out[:HeaderSize+len(sealed)], nil
	}

	out := make([]byte, HeaderSize+len(f.Payload))
	EncodeHeader(out[:HeaderSize], f)
	copy(out[HeaderSize:], f.Payload)
	return out, nil
}

// SealPrebuiltWire finalizes and optionally encrypts in-place a wire buffer where:
//   - wire[:HeaderSize] is reserved for the NDP2 header
//   - wire[HeaderSize : HeaderSize+plainLen] already holds the plaintext payload
//   - cap(wire) >= HeaderSize + plainLen + cipher.Overhead() when cipher != nil
func SealPrebuiltWire(wire []byte, plainLen int, f Frame, cipher *SessionCipher) ([]byte, error) {
	if plainLen > MaxPayloadSize {
		return nil, ErrFrameTooLarge
	}
	if cipher == nil {
		EncodeHeaderLen(wire[:HeaderSize], f, plainLen)
		return wire[:HeaderSize+plainLen], nil
	}
	f.Flags |= FlagEncrypted
	encLen := plainLen + cipher.Overhead()
	if encLen > MaxPayloadSize {
		return nil, ErrFrameTooLarge
	}
	EncodeHeaderLen(wire[:HeaderSize], f, encLen)
	plain := wire[HeaderSize : HeaderSize+plainLen]
	sealed, err := cipher.SealTo(plain[:0], f.Seq, plain, wire[:HeaderSize])
	if err != nil {
		return nil, err
	}
	return wire[:HeaderSize+len(sealed)], nil
}

// DecodeFrame decodes a serialized NDP2 frame. If FlagEncrypted is set, cipher must be non-nil
// and decrypts + verifies the AEAD tag in place inside raw (zero allocation).
func DecodeFrame(raw []byte, cipher *SessionCipher) (Frame, error) {
	f, n, err := DecodeHeader(raw)
	if err != nil {
		return Frame{}, err
	}
	if uint32(len(raw)-HeaderSize) != n {
		return Frame{}, fmt.Errorf("%w: got %d, want %d", ErrLengthMismatch, len(raw)-HeaderSize, n)
	}
	body := raw[HeaderSize:]
	if f.Flags&FlagEncrypted != 0 {
		if cipher == nil {
			return Frame{}, errors.New("transport: encrypted frame received without session cipher")
		}
		plain, err := cipher.OpenTo(body[:0], f.Seq, body, raw[:HeaderSize])
		if err != nil {
			return Frame{}, err
		}
		f.Payload = plain
		return f, nil
	}
	f.Payload = body
	return f, nil
}
