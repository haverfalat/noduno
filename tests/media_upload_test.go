package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"noduno/internal/agent/files"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type mediaUploadSocket struct {
	input   [][]byte
	replies []protocol.FilesFrame
}

func (s *mediaUploadSocket) NextReader() (int, io.Reader, error) {
	if len(s.input) == 0 {
		return 0, nil, io.EOF
	}
	frame := s.input[0]
	s.input = s.input[1:]
	return 1, bytes.NewReader(frame), nil
}
func (s *mediaUploadSocket) WriteMessage(_ int, raw []byte) error {
	var ack protocol.FilesFrame
	if err := json.Unmarshal(raw, &ack); err != nil {
		return err
	}
	s.replies = append(s.replies, ack)
	return nil
}
func (*mediaUploadSocket) Close() error                     { return nil }
func (*mediaUploadSocket) SetReadLimit(int64)               {}
func (*mediaUploadSocket) SetReadDeadline(time.Time) error  { return nil }
func (*mediaUploadSocket) SetWriteDeadline(time.Time) error { return nil }

func TestBrowserMediaUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example.wav")
	data := bytes.Repeat([]byte{0, 1, 2, 3, 255}, 128001)
	s := &mediaUploadSocket{}
	send := func(frame any) {
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		s.input = append(s.input, raw)
	}
	send(map[string]any{"Op": "upload", "Path": path, "Total": len(data), "Transfer": "abcdef0123456789abcdef0123456789", "Offset": 0})
	const chunk = 256 * 1024
	for off := 0; off < len(data); off += chunk {
		send(map[string]any{"Offset": off, "Data": data[off:min(off+chunk, len(data))]})
	}
	send(map[string]any{"Offset": len(data), "Done": true})
	files.Serve(&client.Stream{Conn: s})
	if len(s.replies) != 5 || !s.replies[4].Done || s.replies[4].Error != "" {
		t.Fatalf("unexpected replies: %+v", s.replies)
	}
	for i, ack := range s.replies[:4] {
		if ack.Offset != int64(min(i*chunk, len(data))) {
			t.Fatalf("ack %d: %+v", i, ack)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("staging failed: %v", err)
	}
}
