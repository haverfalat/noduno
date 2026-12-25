package client

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"time"

	"noduno/pkg/protocol"
)

var ErrIntegrity = errors.New("file SHA-256 mismatch")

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
	binaryAck := n != 0 && (s.IsDirect() || s.ndp2)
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
		written, err := dst.Write(part.Data)
		if err != nil {
			return st, err
		}
		if written != len(part.Data) {
			return st, io.ErrShortWrite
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
		if binaryAck {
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
