package tests

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"

	"noduno/internal/agent/files"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

func testFileStream(t *testing.T, serve func(*client.Stream) error) (*client.Stream, <-chan error) {
	t.Helper()
	done := make(chan error, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		if err := conn.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
			done <- err
			return
		}
		done <- serve(&client.Stream{Conn: conn})
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return &client.Stream{Conn: conn}, done
}

type benchmarkFileSocket struct {
	incoming [][]byte
	acks     []int64
}

func (s *benchmarkFileSocket) Close() error                     { return nil }
func (s *benchmarkFileSocket) SetReadDeadline(time.Time) error  { return nil }
func (s *benchmarkFileSocket) SetReadLimit(int64)               {}
func (s *benchmarkFileSocket) SetWriteDeadline(time.Time) error { return nil }

func (s *benchmarkFileSocket) NextReader() (int, io.Reader, error) {
	if len(s.incoming) == 0 {
		return 0, nil, io.EOF
	}
	packet := s.incoming[0]
	s.incoming = s.incoming[1:]
	return websocket.BinaryMessage, bytes.NewReader(packet), nil
}

func (s *benchmarkFileSocket) WriteMessage(_ int, raw []byte) error {
	if transport.IsNDP2(raw) && raw[3] == transport.MsgFileChunk {
		offset := int64(binary.BigEndian.Uint64(raw[transport.HeaderSize:]))
		s.acks = append(s.acks, offset+int64(len(raw)-transport.HeaderSize-8))
	}
	return nil
}

func BenchmarkFileTransfer256KiB(b *testing.B) {
	const size = 256 << 10
	b.Setenv("NODUNO_FILE_CHUNK_KIB", "1024")
	data := make([]byte, size)
	header := protocol.FilesFrame{ChunkSize: 1 << 20, Total: size}

	b.Run("upload", func(b *testing.B) {
		b.SetBytes(size)
		b.ReportAllocs()
		for b.Loop() {
			socket := &benchmarkFileSocket{}
			stream := &client.Stream{Conn: socket}
			next := func() (protocol.FilesFrame, error) {
				if len(socket.acks) == 0 {
					return protocol.FilesFrame{}, io.EOF
				}
				offset := socket.acks[0]
				socket.acks = socket.acks[1:]
				return protocol.FilesFrame{Op: "ack", Offset: offset}, nil
			}
			if _, err := stream.SendFileBody(bytes.NewReader(data), header, next, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("download", func(b *testing.B) {
		body, err := transport.EncodeFrame(transport.Frame{
			Type: transport.MsgFileChunk, Flags: transport.FlagBinary, Payload: append(make([]byte, 8), data...),
		}, nil)
		if err != nil {
			b.Fatal(err)
		}
		sum := sha256.Sum256(data)
		packets := [][]byte{
			[]byte(`{"chunk_size":1048576,"Total":262144}`),
			body,
			[]byte(`{"Done":true,"Offset":262144,"Total":262144,"sha256":"` + hex.EncodeToString(sum[:]) + `"}`),
		}
		b.SetBytes(size)
		b.ReportAllocs()
		for b.Loop() {
			stream := &client.Stream{Conn: &benchmarkFileSocket{incoming: packets}}
			if _, err := stream.DownloadTo(io.Discard, protocol.FilesFrame{}, size, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func waitForFilePeer(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("file peer did not finish")
	}
}

func TestInterruptedUploadResumesFromAcknowledgedChunk(t *testing.T) {
	const chunkSize = 64 << 10
	payload := bytes.Repeat([]byte("upload data\n"), chunkSize/4)
	path := filepath.Join(t.TempDir(), "received.txt")
	upload := protocol.FilesFrame{
		Op: "upload", Path: path, Transfer: strings.Repeat("a", 32),
		Total: int64(len(payload)), ChunkSize: chunkSize, Offset: -1,
	}
	serve := func(stream *client.Stream) error {
		files.Serve(stream)
		return nil
	}

	stream, done := testFileStream(t, serve)
	if err := stream.WriteJSON(upload); err != nil {
		t.Fatal(err)
	}
	var start protocol.FilesFrame
	if err := stream.ReadJSON(&start); err != nil {
		t.Fatal(err)
	}
	if start.Offset != 0 || start.ChunkSize != chunkSize {
		t.Fatalf("unexpected upload header: %#v", start)
	}
	if err := stream.WriteJSON(protocol.FilesFrame{ChunkSize: chunkSize, Data: payload[:chunkSize]}); err != nil {
		t.Fatal(err)
	}
	var ack protocol.FilesFrame
	if err := stream.ReadJSON(&ack); err != nil || ack.Op != "ack" || ack.Offset != chunkSize {
		t.Fatalf("chunk acknowledgement = %#v, err = %v", ack, err)
	}
	_ = stream.Conn.Close()
	waitForFilePeer(t, done)

	stream, done = testFileStream(t, serve)
	stats, err := stream.UploadFile(bytes.NewReader(payload), upload, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForFilePeer(t, done)
	if stats.Bytes != int64(len(payload)-chunkSize) {
		t.Fatalf("resumed upload sent %d bytes, want %d", stats.Bytes, len(payload)-chunkSize)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("resumed upload did not produce the original file: %v", err)
	}
}

func TestInterruptedDownloadKeepsAcknowledgedChunk(t *testing.T) {
	t.Setenv("NODUNO_FILE_CHUNK_KIB", "64")
	const chunkSize = 64 << 10
	payload := bytes.Repeat([]byte("download data\n"), chunkSize/4)
	dir := t.TempDir()
	path := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	dst, err := os.Create(filepath.Join(dir, "download.txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dst.Close() })

	stream, done := testFileStream(t, func(peer *client.Stream) error {
		var request protocol.FilesFrame
		if err := peer.ReadJSON(&request); err != nil {
			return err
		}
		if err := peer.WriteJSON(protocol.FilesFrame{ChunkSize: chunkSize, Total: int64(len(payload))}); err != nil {
			return err
		}
		if err := peer.WriteJSON(protocol.FilesFrame{ChunkSize: chunkSize, Data: payload[:chunkSize]}); err != nil {
			return err
		}
		var ack protocol.FilesFrame
		if err := peer.ReadJSON(&ack); err != nil {
			return err
		}
		if ack.Op != "ack" || ack.Offset != chunkSize {
			return errors.New("first download chunk was not acknowledged")
		}
		return nil
	})
	request := protocol.FilesFrame{Op: "download", Path: path}
	if _, err := stream.DownloadFile(dst, request, nil); err == nil {
		t.Fatal("interrupted download unexpectedly succeeded")
	}
	waitForFilePeer(t, done)
	info, err := dst.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != chunkSize {
		t.Fatalf("download retained %d bytes, want %d", info.Size(), chunkSize)
	}

	stream, done = testFileStream(t, func(peer *client.Stream) error {
		files.Serve(peer)
		return nil
	})
	request.Offset = info.Size()
	if _, err := stream.DownloadFile(dst, request, nil); err != nil {
		t.Fatal(err)
	}
	waitForFilePeer(t, done)
	if data, err := os.ReadFile(dst.Name()); err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("resumed download did not produce the original file: %v", err)
	}
}
