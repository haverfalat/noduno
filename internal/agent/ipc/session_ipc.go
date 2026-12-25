package ipc

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync/atomic"

	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

type Request struct {
	Tiles       bool                      `json:"tiles,omitempty"`
	BinaryMedia bool                      `json:"binary_media,omitempty"`
	AllowPatch  bool                      `json:"allow_patch,omitempty"`
	ID          string                    `json:"id"`
	Op          string                    `json:"op"`
	Token       string                    `json:"token,omitempty"`
	SessionID   uint32                    `json:"session_id,omitempty"`
	Username    string                    `json:"username,omitempty"`
	Display     int                       `json:"display,omitempty"`
	ReqW        int                       `json:"req_w,omitempty"`
	ReqH        int                       `json:"req_h,omitempty"`
	FPS         int                       `json:"fps,omitempty"`
	Scale       float64                   `json:"scale,omitempty"`
	Quality     int                       `json:"quality,omitempty"`
	Format      string                    `json:"format,omitempty"`
	LastHash    uint64                    `json:"last_hash,omitempty"`
	ScreenFrame *protocol.ScreenFrame     `json:"screen_frame,omitempty"`
	ClipText    string                    `json:"clip_text,omitempty"`
	Popup       *protocol.PopupRequest    `json:"popup,omitempty"`
	Lock        *protocol.DeviceLockState `json:"lock,omitempty"`
	Demo        *protocol.DemoConfig      `json:"demo,omitempty"`
	DemoFrame   []byte                    `json:"demo_frame,omitempty"`
	Command     string                    `json:"command,omitempty"`
	Dir         string                    `json:"dir,omitempty"`
	TermData    []byte                    `json:"term_data,omitempty"`
}

type Response struct {
	Patch     bool                      `json:"patch,omitempty"`
	X         int                       `json:"x,omitempty"`
	Y         int                       `json:"y,omitempty"`
	EncodeUS  uint32                    `json:"encode_us,omitempty"`
	ID        string                    `json:"id"`
	Kind      string                    `json:"kind,omitempty"`
	OK        bool                      `json:"ok"`
	Error     string                    `json:"error,omitempty"`
	Displays  []protocol.Display        `json:"displays,omitempty"`
	JPEG      []byte                    `json:"jpeg,omitempty"`
	Width     int                       `json:"width,omitempty"`
	Height    int                       `json:"height,omitempty"`
	Hash      uint64                    `json:"hash,omitempty"`
	Unchanged bool                      `json:"unchanged,omitempty"`
	ClipText  string                    `json:"clip_text,omitempty"`
	PopupRes  *protocol.PopupResult     `json:"popup_res,omitempty"`
	Lock      *protocol.DeviceLockState `json:"lock,omitempty"`
	Output    string                    `json:"output,omitempty"`
	ExitCode  int                       `json:"exit_code,omitempty"`
}

var ipcSeq atomic.Uint64

func Write(conn net.Conn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	payload, comp := transport.CompressIfBeneficial(raw)
	flags := transport.FlagJSON
	if comp {
		flags |= transport.FlagCompressedZstd
	}
	packet := make([]byte, 4+transport.HeaderSize+len(payload))
	binary.BigEndian.PutUint32(packet[:4], uint32(transport.HeaderSize+len(payload)))
	transport.EncodeHeader(packet[4:4+transport.HeaderSize], transport.Frame{
		Version: transport.ProtocolVersion,
		Type:    transport.MsgData,
		Flags:   flags,
		Seq:     ipcSeq.Add(1),
		Payload: payload,
	})
	copy(packet[4+transport.HeaderSize:], payload)
	_, err = conn.Write(packet)
	return err
}

func Read(conn net.Conn, out any) error {
	var lenBuf [4]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(lenBuf[:])
	if n < transport.HeaderSize || n > transport.MaxPayloadSize+transport.HeaderSize {
		return fmt.Errorf("invalid ipc frame length: %d", n)
	}
	wire := make([]byte, n)
	if _, err := io.ReadFull(conn, wire); err != nil {
		return err
	}
	f, err := transport.DecodeFrame(wire, nil)
	if err != nil {
		return err
	}
	payload := f.Payload
	if f.Flags&transport.FlagCompressedZstd != 0 {
		payload, err = transport.Decompress(payload)
		if err != nil {
			return err
		}
	}
	if f.Type == transport.MsgStreamChunk && f.Flags == transport.FlagBinary {
		resp, ok := out.(*Response)
		if !ok || len(payload) < 4 {
			return fmt.Errorf("invalid IPC media response")
		}
		end := 4 + int(binary.BigEndian.Uint32(payload))
		if end < 4 || end >= len(payload) {
			return fmt.Errorf("invalid IPC metadata")
		}
		if err := json.Unmarshal(payload[4:end], resp); err != nil {
			return err
		}
		resp.JPEG = payload[end:]
		return nil
	}
	return json.Unmarshal(payload, out)
}

func WriteMedia(conn net.Conn, resp Response) error {
	data := resp.JPEG
	resp.JPEG = nil
	meta, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	size := 4 + len(meta) + len(data)
	if size > transport.MaxPayloadSize {
		return transport.ErrFrameTooLarge
	}
	packet := make([]byte, 4+transport.HeaderSize+size)
	binary.BigEndian.PutUint32(packet, uint32(len(packet)-4))
	body := packet[4+transport.HeaderSize:]
	transport.EncodeHeader(packet[4:], transport.Frame{Type: transport.MsgStreamChunk, Flags: transport.FlagBinary, Seq: ipcSeq.Add(1), Payload: body})
	binary.BigEndian.PutUint32(body, uint32(len(meta)))
	copy(body[4:], meta)
	copy(body[4+len(meta):], data)
	_, err = conn.Write(packet)
	return err
}
