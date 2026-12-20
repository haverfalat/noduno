package main

import (
	"bufio"
	"bytes"
	"io"
	"os/exec"

	"noduno/internal/transport"
)

// FFmpeg outputs consecutive JPEG images. Preserve split markers and scan
// only newly arrived bytes. A corrupt stream cannot grow without bound.
func cameraPipe(cmd *exec.Cmd, w, h int, stop <-chan struct{}, onFrame func(int, int, []byte, bool) bool) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	finished := make(chan struct{})
	defer func() { close(finished); cmd.Process.Kill(); cmd.Wait() }()
	go func() {
		select {
		case <-stop:
			cmd.Process.Kill()
		case <-finished:
		}
	}()
	return readMJPEG(stdout, func(data []byte) bool { return onFrame(w, h, data, true) })
}

func readMJPEG(r io.Reader, emit func([]byte) bool) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 128<<10), transport.MaxPayloadSize-37)
	pos := 0
	scanner.Split(func(data []byte, eof bool) (int, []byte, error) {
		if len(data) < 2 {
			return 0, nil, nil
		}
		if pos == 0 {
			i := bytes.Index(data, []byte{255, 216})
			if i < 0 {
				return len(data) - 1, nil, nil
			}
			if i > 0 {
				return i, nil, nil
			}
			pos = 2
		}
		if i := bytes.Index(data[pos:], []byte{255, 217}); i >= 0 {
			end := pos + i + 2
			pos = 0
			return end, data[:end], nil
		}
		pos = max(2, len(data)-1)
		return 0, nil, nil
	})
	for scanner.Scan() {
		if !emit(scanner.Bytes()) {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}
