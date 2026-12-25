package remote

import (
	"errors"
	"io"
	"sync"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type terminalInput struct {
	stream *client.Stream
	mu     *sync.Mutex
}

func (t terminalInput) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.stream.WriteJSON(protocol.TerminalFrame{Kind: "input", Data: data}); err != nil {
		return 0, err
	}
	return len(data), nil
}
func (t terminalInput) Close() error { return t.stream.Close() }

type terminalReader struct{ io.Reader }

func (r terminalReader) Read(data []byte) (int, error) {
	n, err := r.Reader.Read(data)
	if errors.Is(err, io.ErrClosedPipe) {
		return n, io.EOF
	}
	return n, err
}
