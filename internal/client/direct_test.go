package client

import (
	"bufio"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"noduno/internal/protocol"
	"noduno/internal/transport"
)

func TestDirectFileTransferEndToEnd(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "src.bin")
	dstPath := filepath.Join(dir, "dst.bin")

	// 16 MiB deterministic payload spanning multiple 1 MiB chunks.
	raw := make([]byte, 16<<20)
	for i := range raw {
		raw[i] = byte(i*131 + (i >> 11))
	}
	if err := os.WriteFile(srcPath, raw, 0600); err != nil {
		t.Fatal(err)
	}

	serverKP, _ := transport.GenerateKeyPair()
	token, _ := transport.GenerateDirectToken()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srvStreamCh := make(chan *Stream, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		ciph, err := transport.DirectServerHandshake(c, serverKP, token, 2*time.Second)
		if err != nil {
			c.Close()
			return
		}
		srvStreamCh <- &Stream{
			ndp2:         true,
			direct:       c,
			directReader: bufio.NewReaderSize(c, 512<<10),
			cipher:       ciph,
			route:        transport.RouteDirectLAN,
		}
	}()

	cliConn, cliCiph, rtt, err := transport.DirectClientHandshake(ln.Addr().String(), serverKP.Pub, token, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cliStream := &Stream{
		ndp2:         true,
		direct:       cliConn,
		directReader: bufio.NewReaderSize(cliConn, 512<<10),
		cipher:       cliCiph,
		route:        transport.RouteDirectLAN,
		directRTT:    rtt,
	}
	defer cliStream.Close()
	srvStream := <-srvStreamCh
	defer srvStream.Close()

	errCh := make(chan error, 1)
	go func() {
		var req protocol.FilesFrame
		if err := srvStream.ReadJSON(&req); err != nil {
			errCh <- err
			return
		}
		f, err := os.Open(srcPath)
		if err != nil {
			errCh <- err
			return
		}
		defer f.Close()
		start := protocol.FilesFrame{ChunkSize: req.ChunkSize, Offset: 0, Total: int64(len(raw))}
		if err := srvStream.WriteJSON(start); err != nil {
			errCh <- err
			return
		}
		next, stop := srvStream.FileReader()
		defer stop()
		_, err = srvStream.SendFileBody(f, start, next, nil)
		errCh <- err
	}()

	dstFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer dstFile.Close()

	t0 := time.Now()
	stats, err := cliStream.DownloadFile(dstFile, protocol.FilesFrame{Op: "download", Path: srcPath}, nil)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("DownloadFile over Direct LAN failed: %v", err)
	}
	if sErr := <-errCh; sErr != nil {
		t.Fatalf("SendFileBody error: %v", sErr)
	}
	if !stats.Verified {
		t.Fatal("expected SHA-256 verified transfer")
	}
	mbps := float64(len(raw)) / (1024 * 1024) / elapsed.Seconds()
	t.Logf("Direct LAN 16 MiB SHA-256 + AEAD transfer completed in %v (%.1f MiB/s) via %s", elapsed, mbps, stats.Route)

	got, err := os.ReadFile(dstPath)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("transferred file bytes mismatch")
	}
}

func TestAudioFrameBinaryRoundTrip(t *testing.T) {
	pcm := make([]byte, 1920) // 40ms @ 24kHz mono PCM16
	for i := range pcm {
		pcm[i] = byte(i * 31)
	}
	orig := AudioFrame{
		SampleRate: 24000,
		Channels:   1,
		Seq:        42,
		Timestamp:  time.Now().UnixMicro(),
		Level:      0.42,
		Data:       pcm,
	}
	// Build header identically to WriteAudioFrame and parse with parseAudio.
	var hdr [audioHeaderSize]byte
	hdr[0] = 3
	hdr[1] = byte(orig.SampleRate >> 24)
	hdr[2] = byte(orig.SampleRate >> 16)
	hdr[3] = byte(orig.SampleRate >> 8)
	hdr[4] = byte(orig.SampleRate)
	hdr[5] = byte(orig.Channels)
	hdr[6] = byte(orig.Seq >> 24)
	hdr[7] = byte(orig.Seq >> 16)
	hdr[8] = byte(orig.Seq >> 8)
	hdr[9] = byte(orig.Seq)
	for i := 0; i < 8; i++ {
		hdr[10+i] = byte(uint64(orig.Timestamp) >> (56 - 8*i))
	}
	// Quick roundtrip via parseAudio.
	payload := append(hdr[:], pcm...)
	parsed, err := parseAudio(payload)
	if err != nil {
		t.Fatalf("parseAudio failed: %v", err)
	}
	if parsed.SampleRate != orig.SampleRate || parsed.Channels != orig.Channels || parsed.Seq != orig.Seq || parsed.Timestamp != orig.Timestamp {
		t.Fatalf("header mismatch: got %+v want %+v", parsed, orig)
	}
	if !bytes.Equal(parsed.Data, pcm) {
		t.Fatalf("PCM data mismatch")
	}
}
