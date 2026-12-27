package files

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"noduno/internal/agent/mediastage"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func receiveFileUpload(conn *client.Stream, r protocol.FilesFrame) error {
	if len(r.Transfer) != 32 || strings.ContainsAny(r.Transfer, "/\\.") {
		return fmt.Errorf("invalid transfer identity")
	}
	if r.MediaUpload {
		path, err := mediastage.Take(r.Path)
		if err != nil {
			return err
		}
		r.Path = path
	} else if dir := filepath.Dir(r.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	path := r.Path + ".noduno-" + r.Transfer
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	if r.Offset == -1 {
		r.Offset = stat.Size()
	}
	if r.Offset != stat.Size() {
		return fmt.Errorf("resume offset differs from staged size %d", stat.Size())
	}
	if r.ChunkSize != 0 {
		if !client.ValidChunk(r.ChunkSize) || r.Offset < 0 || r.Offset > r.Total {
			return fmt.Errorf("invalid upload parameters")
		}
		start := protocol.FilesFrame{ChunkSize: r.ChunkSize, Offset: r.Offset, Total: r.Total}
		if err := conn.WriteJSON(start); err != nil {
			return err
		}
		next, stop := conn.FileReader()
		defer stop()
		stats, err := conn.ReceiveFileBody(f, start, next, nil)
		if err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Rename(path, r.Path); err != nil {
			return err
		}
		return conn.WriteJSON(protocol.FilesFrame{Done: true, WriteUS: stats.Write.Microseconds()})
	}
	if _, err = f.Seek(r.Offset, io.SeekStart); err != nil {
		return err
	}
	offset := r.Offset
	if err := conn.WriteJSON(protocol.FilesFrame{Offset: offset}); err != nil {
		return err
	}
	for {
		var chunk protocol.FilesFrame
		if err := conn.ReadJSON(&chunk); err != nil {
			return err
		}
		if chunk.Op == "cancel" {
			f.Close()
			return os.Remove(path)
		}
		if chunk.Offset != offset {
			return fmt.Errorf("chunk out of order")
		}
		if chunk.Done {
			if offset != r.Total {
				return fmt.Errorf("upload incomplete")
			}
			if err := f.Sync(); err != nil {
				return err
			}
			f.Close()
			if err := os.Rename(path, r.Path); err != nil {
				return err
			}
			return conn.WriteJSON(protocol.FilesFrame{Done: true})
		}
		if offset+int64(len(chunk.Data)) > r.Total {
			return fmt.Errorf("upload exceeds declared size")
		}
		n, err := f.Write(chunk.Data)
		if err != nil {
			return err
		}
		offset += int64(n)
		if err := conn.WriteJSON(protocol.FilesFrame{Offset: offset, Total: r.Total}); err != nil {
			return err
		}
	}
}
