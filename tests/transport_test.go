package tests

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"noduno/pkg/transport"
)

func TestNDP2FrameRoundTripPlainAndEncrypted(t *testing.T) {
	cKP, err := transport.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	sKP, err := transport.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	clientCipher, err := transport.DeriveSessionCipher(cKP, sKP.Pub, "sess-42", true)
	if err != nil {
		t.Fatal(err)
	}
	serverCipher, err := transport.DeriveSessionCipher(sKP, cKP.Pub, "sess-42", false)
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte(`{"op":"proc.list","id":"abc123","data":"hello world"}`)
	wire, err := transport.EncodeFrame(transport.Frame{
		Type: transport.MsgData, Flags: transport.FlagJSON, MsgID: 99, Seq: 1, Payload: payload,
	}, clientCipher)
	if err != nil {
		t.Fatal(err)
	}
	if !transport.IsNDP2(wire) {
		t.Fatal("expected IsNDP2 to be true")
	}

	got, err := transport.DecodeFrame(wire, serverCipher)
	if err != nil {
		t.Fatalf("DecodeFrame failed: %v", err)
	}
	if !bytes.Equal(got.Payload, payload) || got.MsgID != 99 || got.Seq != 1 {
		t.Fatalf("decoded frame mismatch: %+v", got)
	}

	if _, err := transport.DecodeFrame(wire, serverCipher); err != transport.ErrReplayDetected {
		t.Fatalf("expected ErrReplayDetected on replay, got %v", err)
	}

	wire2, err := transport.EncodeFrame(transport.Frame{
		Type: transport.MsgData, Flags: transport.FlagJSON, MsgID: 100, Seq: 2, Payload: payload,
	}, clientCipher)
	if err != nil {
		t.Fatal(err)
	}
	wire2[6] ^= 0xFF
	if _, err := transport.DecodeFrame(wire2, serverCipher); err != transport.ErrAuthFailed {
		t.Fatalf("expected ErrAuthFailed on tampered header, got %v", err)
	}
}

func TestZstdCompressionHeuristics(t *testing.T) {
	small := []byte("short message")
	if out, ok := transport.CompressIfBeneficial(small); ok || !bytes.Equal(out, small) {
		t.Fatal("small payload should bypass compression")
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("A"), 2048)...)
	if _, ok := transport.CompressIfBeneficial(jpeg); ok {
		t.Fatal("JPEG payload should bypass compression")
	}
	jsonPayload := []byte(strings.Repeat(`{"pid":1234,"name":"worker","cpu":1.5,"mem":42000},`, 40))
	comp, ok := transport.CompressIfBeneficial(jsonPayload)
	if !ok {
		t.Fatal("expected repetitive JSON payload to compress")
	}
	decomp, err := transport.Decompress(comp)
	if err != nil || !bytes.Equal(decomp, jsonPayload) {
		t.Fatalf("decompress round-trip failed: err=%v", err)
	}
}

func TestAdaptiveBackoff(t *testing.T) {
	b := transport.NewBackoff(100*time.Millisecond, 2*time.Second)
	for i := 0; i < 12; i++ {
		d := b.Next()
		if d <= 0 || d > 2*time.Second {
			t.Fatalf("backoff out of bounds at step %d: %v", i, d)
		}
	}
}
