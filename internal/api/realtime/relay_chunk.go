package realtime

import (
	"bufio"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/pkg/transport"
)

const (
	maxBufferedRelayPayload = 256 << 10
	relayBatchSize          = 64 << 10
)

var relayWriterPool = sync.Pool{
	New: func() any {
		return bufio.NewWriterSize(nil, relayBatchSize)
	},
}

func RelayChunk(dst, src *websocket.Conn, session string, scratch *[]byte) (int, []byte, bool, error) {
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
		allowed = f.Type == transport.MsgFileChunk || (f.Type == transport.MsgAck && size == 8)
	}
	if err != nil || kind != websocket.BinaryMessage || !allowed || f.Flags != transport.FlagBinary {
		tail, readErr := io.ReadAll(r)
		if readErr != nil {
			return 0, nil, false, readErr
		}
		return kind, append(h[:], tail...), false, nil
	}
	start := time.Now()
	dst.SetWriteDeadline(start.Add(15 * time.Second))
	if err := relayBinary(dst, kind, r, h[:], int(size), scratch); err != nil {
		return 0, nil, false, err
	}
	transport.Global.RecordRelay(time.Since(start))
	total := int(size) + len(h)
	transport.Global.RecordRX(total)
	transport.Global.RecordTX(total, total, false)
	return kind, nil, true, nil
}

func relayBinary(dst *websocket.Conn, kind int, src io.Reader, header []byte, size int, scratch *[]byte) error {
	if size <= maxBufferedRelayPayload {
		n := len(header) + size
		*scratch = slices.Grow((*scratch)[:0], n)
		wire := (*scratch)[:n]
		copy(wire, header)
		if _, err := io.ReadFull(src, wire[len(header):]); err != nil {
			return err
		}
		if err := requireEOF(src); err != nil {
			return err
		}
		return dst.WriteMessage(kind, wire)
	}

	w, err := dst.NextWriter(kind)
	if err != nil {
		return err
	}
	bw := relayWriterPool.Get().(*bufio.Writer)
	bw.Reset(w)
	defer func() {
		bw.Reset(nil)
		relayWriterPool.Put(bw)
	}()
	if _, err := bw.Write(header); err != nil {
		return err
	}
	*scratch = slices.Grow((*scratch)[:0], relayBatchSize)
	if _, err := io.CopyBuffer(bw, io.LimitReader(src, int64(size)), (*scratch)[:relayBatchSize]); err != nil {
		return err
	}
	if err := requireEOF(src); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return w.Close()
}

func requireEOF(r io.Reader) error {
	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err != io.EOF {
		return transport.ErrLengthMismatch
	}
	return nil
}
