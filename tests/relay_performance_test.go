package tests

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"

	"noduno/internal/api/realtime"
	"noduno/pkg/transport"
)

func relaySocketPair(t testing.TB) (front, back *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			accepted <- conn
		}
	}))
	t.Cleanup(server.Close)
	front, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	back = <-accepted
	t.Cleanup(func() { _ = front.Close(); _ = back.Close() })
	for _, conn := range []*websocket.Conn{front, back} {
		if err := conn.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := conn.SetWriteDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	return front, back
}

func TestRelayForwardsBinaryFileAcknowledgement(t *testing.T) {
	sender, source := relaySocketPair(t)
	receiver, destination := relaySocketPair(t)
	wire, err := transport.EncodeFrame(transport.Frame{
		Type: transport.MsgAck, Flags: transport.FlagBinary, Payload: []byte{0, 0, 0, 0, 0, 1, 0, 0},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.WriteMessage(websocket.BinaryMessage, wire); err != nil {
		t.Fatal(err)
	}
	var scratch []byte
	_, _, forwarded, err := realtime.RelayChunk(destination, source, "files", &scratch)
	if err != nil || !forwarded {
		t.Fatalf("file acknowledgement was not streamed: %v", err)
	}
	_, data, err := receiver.ReadMessage()
	if err != nil || string(data) != string(wire) {
		t.Fatalf("relayed acknowledgement differs from the original: %v", err)
	}
}

func BenchmarkDemoRelay256KiB(b *testing.B) {
	benchmarkDemoRelay(b, 256<<10)
}

func BenchmarkDemoRelay1MiB(b *testing.B) {
	benchmarkDemoRelay(b, 1<<20)
}

func benchmarkDemoRelay(b *testing.B, size int) {
	wire, err := transport.EncodeFrame(transport.Frame{
		Type: transport.MsgStreamChunk, Flags: transport.FlagBinary, Payload: make([]byte, size),
	}, nil)
	if err != nil {
		b.Fatal(err)
	}
	for _, streamed := range []bool{false, true} {
		name := "buffered"
		if streamed {
			name = "binary-fast-path"
		}
		b.Run(name, func(b *testing.B) {
			sender, source := relaySocketPair(b)
			receiver, destination := relaySocketPair(b)
			results := make(chan error, 2)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			b.ResetTimer()
			go func() {
				for range b.N {
					if err := sender.WriteMessage(websocket.BinaryMessage, wire); err != nil {
						results <- err
						return
					}
				}
				results <- nil
			}()
			go func() {
				var scratch [64 << 10]byte
				for range b.N {
					_, r, err := receiver.NextReader()
					if err != nil {
						results <- err
						return
					}
					if n, err := io.CopyBuffer(io.Discard, r, scratch[:]); err != nil || n != int64(len(wire)) {
						results <- fmt.Errorf("incomplete relay message: %d bytes, %v", n, err)
						return
					}
				}
				results <- nil
			}()

			var scratch []byte
			for range b.N {
				if streamed {
					_, _, forwarded, err := realtime.RelayChunk(destination, source, "sysmgmt", &scratch)
					if err != nil || !forwarded {
						b.Fatalf("relay did not stream the demo frame: %v", err)
					}
				} else {
					kind, data, err := source.ReadMessage()
					if err != nil {
						b.Fatal(err)
					}
					if _, err := transport.DecodeFrame(data, nil); err != nil {
						b.Fatal(err)
					}
					if err := destination.WriteMessage(kind, data); err != nil {
						b.Fatal(err)
					}
				}
			}
			for range 2 {
				if err := <-results; err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
