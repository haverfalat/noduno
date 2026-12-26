package client

import (
	"encoding/binary"
	"errors"
	"math"

	"noduno/pkg/transport"
)

type MediaFrame struct {
	Format string
	Width  int
	Height int
	Seq    uint64
	Data   []byte

	Started                      int64
	CaptureUS, EncodeUS, Dropped uint32
	Patch                        bool
	X, Y                         int
}

func (s *Stream) WriteMediaFrame(m MediaFrame) error {
	var hdr [37]byte
	h := hdr[:13]
	h[0] = 1
	if m.Format == "png" {
		h[0] = 2
	} else if m.Format == "h264" {
		h[0] = 4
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
	fmtCode := p[0] & 63
	if len(p) <= 13 || (fmtCode != 1 && fmtCode != 2 && fmtCode != 4) {
		return MediaFrame{}, errors.New("invalid media header")
	}
	m := MediaFrame{Format: "jpeg", Width: int(binary.BigEndian.Uint16(p[1:])), Height: int(binary.BigEndian.Uint16(p[3:])), Seq: binary.BigEndian.Uint64(p[5:]), Data: p[13:]}
	if fmtCode == 2 {
		m.Format = "png"
	} else if fmtCode == 4 {
		m.Format = "h264"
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

type AudioFrame struct {
	SampleRate int
	Channels   int
	Seq        uint32
	Timestamp  int64
	Level      float32
	Data       []byte
}

const audioHeaderSize = 25

func (s *Stream) WriteAudioFrame(a AudioFrame) error {
	if a.SampleRate <= 0 || len(a.Data) == 0 {
		return errors.New("invalid audio frame")
	}
	ch := a.Channels
	if ch <= 0 {
		ch = 1
	}
	var hdr [audioHeaderSize]byte
	hdr[0] = 3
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
