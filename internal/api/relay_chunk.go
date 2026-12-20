package api

import (
	"io"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/transport"
)

// Only known binary payload types are eligible. All operation requests,
// config, legacy and compressed JSON continue through session inspection.
func relayChunk(dst, src *websocket.Conn, session string, scratch *[]byte) (int, []byte, bool, error) {
	kind, r, err := src.NextReader()
	if err != nil {
		return 0, nil, false, err
	}
	var h [transport.HeaderSize]byte
	n, err := io.ReadFull(r, h[:])
	if err == io.ErrUnexpectedEOF {
		return kind, h[:n], false, nil
	}
	if err != nil {
		return 0, nil, false, err
	}
	f, size, err := transport.DecodeHeader(h[:])
	allowed := f.Type == transport.MsgStreamChunk
	if session == "files" {
		allowed = f.Type == transport.MsgFileChunk
	}
	if err != nil || kind != websocket.BinaryMessage || !allowed || f.Flags != transport.FlagBinary {
		tail, err := io.ReadAll(r)
		return kind, append(h[:], tail...), false, err
	}
	start := time.Now()
	dst.SetWriteDeadline(start.Add(15 * time.Second))
	w, err := dst.NextWriter(kind)
	if err != nil {
		return 0, nil, false, err
	}
	if _, err = w.Write(h[:]); err != nil {
		return 0, nil, false, err
	}
	if *scratch == nil {
		*scratch = make([]byte, 64<<10)
	}
	written, err := io.CopyBuffer(w, r, *scratch)
	if err != nil {
		return 0, nil, false, err
	}
	if written != int64(size) {
		return 0, nil, false, transport.ErrLengthMismatch
	}
	if err = w.Close(); err != nil {
		return 0, nil, false, err
	}
	transport.Global.RecordRelay(time.Since(start))
	total := int(size) + len(h)
	transport.Global.RecordRX(total)
	transport.Global.RecordTX(total, total, false)
	return kind, nil, true, nil
}
