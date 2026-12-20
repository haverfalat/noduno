package client

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"noduno/internal/protocol"
	"noduno/internal/transport"
)

const fileWindow = 32

var interactiveStreams atomic.Int64

// A smaller bulk credit window limits bursts when media shares the uplink.
// Keep the offset ring size fixed while the allowed number of credits varies.
func InteractiveStream() func() {
	interactiveStreams.Add(1)
	return func() { interactiveStreams.Add(-1) }
}

func fileCredits(window int, direct bool) int {
	if interactiveStreams.Load() > 0 {
		if direct {
			return min(window, 16)
		}
		return min(window, 4)
	}
	if direct {
		return window
	}
	return min(window, 16)
}

func FileChunkSize() int {
	n, _ := strconv.Atoi(os.Getenv("NODUNO_FILE_CHUNK_KIB"))
	if n < 64 || n > 1024 {
		return 1024 << 10 // 1 MiB default chunk size for high-throughput LAN & WAN transfers
	}
	return n << 10
}

func ValidChunk(n int) bool { return n >= 64<<10 && n <= 1<<20 }

type FileStats struct {
	Bytes                int64
	Read, Write, Elapsed time.Duration
	Verified             bool
	Route                string
}

type Progress func(int64, int64)

// FileReader is scoped to one transfer. Keep servicing WebSocket pings even
// while the consumer is paused. At most one credit window can arrive.
func (s *Stream) FileReader() (func() (protocol.FilesFrame, error), func()) {
	type result struct {
		frame protocol.FilesFrame
		err   error
	}
	q := make(chan result, fileWindow)
	stop := make(chan struct{})
	go func() {
		defer close(q)
		for {
			f, err := s.readFile()
			select {
			case q <- result{f, err}:
			case <-stop:
				return
			}
			if err != nil || f.Done {
				return
			}
		}
	}()
	return func() (protocol.FilesFrame, error) {
		r, ok := <-q
		if !ok {
			return protocol.FilesFrame{}, io.ErrUnexpectedEOF
		}
		if r.frame.Error != "" {
			return r.frame, errors.New(r.frame.Error)
		}
		return r.frame, r.err
	}, func() { close(stop) }
}

func (s *Stream) readFile() (protocol.FilesFrame, error) {
	var f protocol.FilesFrame
	p, err := s.readChunkMessage()
	if err != nil {
		return f, err
	}
	transport.Global.RecordRX(len(p))
	if transport.IsNDP2(p) {
		s.mu.Lock()
		cipher := s.cipher
		s.mu.Unlock()
		wire, err := transport.DecodeFrame(p, cipher)
		if err != nil {
			return f, err
		}
		p = wire.Payload
		if wire.Type == transport.MsgFileChunk {
			if wire.Flags&^transport.FlagEncrypted != transport.FlagBinary || len(p) <= 8 || len(p) > 8+1<<20 {
				return f, errors.New("invalid binary file chunk")
			}
			f.Offset = int64(binary.BigEndian.Uint64(p))
			f.Data = p[8:]
			f.ChunkSize = len(f.Data)
			return f, nil
		}
		if wire.Type == transport.MsgAck && wire.Flags&^transport.FlagEncrypted == transport.FlagBinary && len(p) == 8 {
			f.Op = "ack"
			f.Offset = int64(binary.BigEndian.Uint64(p))
			return f, nil
		}
		if wire.Type != transport.MsgData || wire.Flags&transport.FlagJSON == 0 {
			return f, errors.New("expected file control")
		}
		if wire.Flags&transport.FlagCompressedZstd != 0 {
			p, err = transport.Decompress(p)
			if err != nil {
				return f, err
			}
		}
	}
	err = json.Unmarshal(p, &f)
	return f, err
}

// FileSource supports sequential streaming and hashing a resumed prefix.
type FileSource interface {
	io.Reader
	io.ReaderAt
	io.Seeker
}

func fileHash(file FileSource, offset int64) (hash.Hash, error) {
	h := sha256.New()
	if offset > 0 {
		if _, err := io.CopyN(h, io.NewSectionReader(file, 0, offset), offset); err != nil {
			return nil, err
		}
	}
	_, err := file.Seek(offset, io.SeekStart)
	return h, err
}

// SendFileBody pipelines disk reads + SHA-256 hashing ahead of network transmission
// across a 32-chunk sliding credit window (up to 32 MiB in flight).
func (s *Stream) SendFileBody(src FileSource, start protocol.FilesFrame, next func() (protocol.FilesFrame, error), progress Progress) (st FileStats, err error) {
	begin := time.Now()
	defer func() { st.Elapsed = time.Since(begin) }()
	offset, total, n := start.Offset, start.Total, start.ChunkSize
	if offset < 0 || offset > total || (n != 0 && !ValidChunk(n)) {
		return st, errors.New("invalid file negotiation")
	}
	h, err := fileHash(src, offset)
	if err != nil {
		return st, err
	}
	direct := s.IsDirect()
	window := fileWindow
	if n == 0 {
		window = 1
		n = 64 << 10
	}

	// Read-ahead pipeline: 4 recycled chunk buffers overlap disk reads & SHA-256 with socket writes.
	const pipeDepth = 4
	type readChunk struct {
		buf    []byte
		len    int
		offset int64
		read   time.Duration
		err    error
	}
	freeCh := make(chan []byte, pipeDepth)
	readyCh := make(chan readChunk, pipeDepth)
	stopRead := make(chan struct{})
	defer close(stopRead)
	for i := 0; i < pipeDepth; i++ {
		freeCh <- make([]byte, n)
	}

	go func(startOff int64) {
		defer close(readyCh)
		cur := startOff
		for cur < total {
			var b []byte
			select {
			case b = <-freeCh:
			case <-stopRead:
				return
			}
			want := int(min(int64(n), total-cur))
			data := b[:want]
			t := time.Now()
			_, rErr := io.ReadFull(src, data)
			d := time.Since(t)
			if rErr == nil && start.ChunkSize != 0 {
				h.Write(data)
			}
			select {
			case readyCh <- readChunk{buf: b, len: want, offset: cur, read: d, err: rErr}:
			case <-stopRead:
				return
			}
			if rErr != nil {
				return
			}
			cur += int64(want)
		}
	}(offset)

	var ends [fileWindow]int64
	sent, acked := 0, 0
	for offset < total || acked < sent {
		for offset < total && sent-acked < fileCredits(window, direct) {
			rc, ok := <-readyCh
			if !ok {
				return st, io.ErrUnexpectedEOF
			}
			if rc.err != nil {
				return st, rc.err
			}
			st.Read += rc.read
			data := rc.buf[:rc.len]
			if start.ChunkSize != 0 {
				var hdr [8]byte
				binary.BigEndian.PutUint64(hdr[:], uint64(rc.offset))
				_ = s.SetWriteDeadline(time.Now().Add(30 * time.Second))
				err = s.writeChunk(transport.MsgFileChunk, hdr[:], data)
			} else {
				err = s.WriteJSONTimeout(protocol.FilesFrame{Data: data, Offset: rc.offset, Total: total}, 30*time.Second)
			}
			freeCh <- rc.buf
			if err != nil {
				return st, err
			}
			offset = rc.offset + int64(rc.len)
			ends[sent%window] = offset
			sent++
		}
		ack, err := next()
		if err != nil {
			return st, err
		}
		if ack.Done || ack.Offset != ends[acked%window] {
			return st, errors.New("file acknowledgement mismatch")
		}
		acked++
		st.Bytes = ack.Offset - start.Offset
		if progress != nil {
			progress(ack.Offset, total)
		}
	}
	finish := protocol.FilesFrame{Done: true, Offset: offset, Total: total}
	if start.ChunkSize != 0 {
		finish.SHA256 = hex.EncodeToString(h.Sum(nil))
		finish.ReadUS = st.Read.Microseconds()
	}
	err = s.WriteJSONTimeout(finish, 30*time.Second)
	return st, err
}

var ErrIntegrity = errors.New("file SHA-256 mismatch")

// ReceiveFileBody verifies the complete file, including the resumed prefix, using a 4 MiB
// buffered disk writer and compact binary ACKs on direct connections.
func (s *Stream) ReceiveFileBody(dst *os.File, start protocol.FilesFrame, next func() (protocol.FilesFrame, error), progress Progress) (st FileStats, err error) {
	begin := time.Now()
	defer func() { st.Elapsed = time.Since(begin) }()
	if start.Offset < 0 || start.Offset > start.Total || (start.ChunkSize != 0 && !ValidChunk(start.ChunkSize)) {
		return st, errors.New("invalid file header")
	}
	h, err := fileHash(dst, start.Offset)
	if err != nil {
		return st, err
	}
	st, err = s.receiveFile(dst, h, start, next, progress)
	if err != nil {
		return st, err
	}
	if err = dst.Truncate(start.Total); err != nil {
		return st, err
	}
	return st, dst.Sync()
}

func (s *Stream) receiveFile(dst io.Writer, h hash.Hash, start protocol.FilesFrame, next func() (protocol.FilesFrame, error), progress Progress) (st FileStats, err error) {
	begin := time.Now()
	defer func() { st.Elapsed = time.Since(begin) }()
	offset, total, n := start.Offset, start.Total, start.ChunkSize
	direct := s.IsDirect()
	bw := bufio.NewWriterSize(dst, 4<<20)
	part := start
	for {
		if n != 0 || st.Bytes != 0 {
			part, err = next()
			if err != nil {
				return st, err
			}
		}
		if part.Offset != offset {
			return st, errors.New("file chunk out of order")
		}
		if part.Done {
			if offset != total || part.Total != total || len(part.Data) != 0 {
				return st, errors.New("incomplete transfer")
			}
			t := time.Now()
			if err = bw.Flush(); err != nil {
				return st, err
			}
			st.Write += time.Since(t)
			if n != 0 {
				if part.SHA256 != hex.EncodeToString(h.Sum(nil)) {
					return st, ErrIntegrity
				}
				st.Verified = true
				st.Read = time.Duration(part.ReadUS) * time.Microsecond
			}
			return st, nil
		}
		if len(part.Data) == 0 || int64(len(part.Data)) > total-offset || (n != 0 && (part.ChunkSize != len(part.Data) || len(part.Data) > n)) {
			return st, fmt.Errorf("invalid file chunk at %d", offset)
		}
		t := time.Now()
		if _, err = bw.Write(part.Data); err != nil {
			return st, err
		}
		st.Write += time.Since(t)
		if n != 0 {
			h.Write(part.Data)
		}
		offset += int64(len(part.Data))
		st.Bytes += int64(len(part.Data))
		if progress != nil {
			progress(offset, total)
		}
		if direct && n != 0 {
			err = s.WriteBinaryAck(uint64(offset), 30*time.Second)
		} else {
			err = s.WriteJSONTimeout(protocol.FilesFrame{Op: "ack", Offset: offset}, 30*time.Second)
		}
		if err != nil {
			return st, err
		}
	}
}

func (s *Stream) DownloadFile(dst *os.File, req protocol.FilesFrame, progress Progress) (FileStats, error) {
	return s.downloadFile(req, func(first protocol.FilesFrame, next func() (protocol.FilesFrame, error)) (FileStats, error) {
		return s.ReceiveFileBody(dst, first, next, progress)
	})
}

// DownloadTo verifies a complete transfer into a writer. maxSize limits bytes staged by the caller.
func (s *Stream) DownloadTo(dst io.Writer, req protocol.FilesFrame, maxSize int64, progress Progress) (FileStats, error) {
	return s.downloadFile(req, func(first protocol.FilesFrame, next func() (protocol.FilesFrame, error)) (FileStats, error) {
		if first.Offset != 0 || first.Total < 0 {
			return FileStats{}, errors.New("invalid download header")
		}
		if first.Total > maxSize {
			return FileStats{}, fmt.Errorf("download exceeds the %d MiB browser limit", maxSize>>20)
		}
		return s.receiveFile(dst, sha256.New(), first, next, progress)
	})
}

func (s *Stream) downloadFile(req protocol.FilesFrame, receive func(protocol.FilesFrame, func() (protocol.FilesFrame, error)) (FileStats, error)) (FileStats, error) {
	req.ChunkSize = FileChunkSize()
	if err := s.WriteJSONTimeout(req, 30*time.Second); err != nil {
		return FileStats{}, err
	}
	next, stop := s.FileReader()
	defer stop()
	first, err := next()
	if err != nil {
		return FileStats{}, err
	}
	if first.Offset != req.Offset || (first.ChunkSize != 0 && first.ChunkSize != req.ChunkSize) {
		return FileStats{}, errors.New("download negotiation mismatch")
	}
	st, err := receive(first, next)
	st.Route = s.RouteLabel()
	return st, err
}

func (s *Stream) UploadFile(src FileSource, req protocol.FilesFrame, progress Progress) (FileStats, error) {
	req.ChunkSize = FileChunkSize()
	if err := s.WriteJSONTimeout(req, 30*time.Second); err != nil {
		return FileStats{}, err
	}
	next, stop := s.FileReader()
	defer stop()
	first, err := next()
	if err != nil {
		return FileStats{}, err
	}
	if first.Done || (first.ChunkSize != 0 && first.ChunkSize != req.ChunkSize) {
		return FileStats{}, errors.New("upload negotiation mismatch")
	}
	first.Total = req.Total
	st, err := s.SendFileBody(src, first, next, progress)
	if err != nil {
		return st, err
	}
	finish, err := next()
	if err != nil {
		return st, err
	}
	if !finish.Done {
		return st, errors.New("missing upload confirmation")
	}
	st.Verified = first.ChunkSize != 0
	st.Write = time.Duration(finish.WriteUS) * time.Microsecond
	st.Route = s.RouteLabel()
	return st, nil
}
