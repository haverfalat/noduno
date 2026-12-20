package transport

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestNDP2FrameRoundTripPlainAndEncrypted(t *testing.T) {
	cKP, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	sKP, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	clientCipher, err := DeriveSessionCipher(cKP, sKP.Pub, "sess-42", true)
	if err != nil {
		t.Fatal(err)
	}
	serverCipher, err := DeriveSessionCipher(sKP, cKP.Pub, "sess-42", false)
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte(`{"op":"proc.list","id":"abc123","data":"hello world"}`)
	wire, err := EncodeFrame(Frame{
		Type: MsgData, Flags: FlagJSON, MsgID: 99, Seq: 1, Payload: payload,
	}, clientCipher)
	if err != nil {
		t.Fatal(err)
	}
	if !IsNDP2(wire) {
		t.Fatal("expected IsNDP2 to be true")
	}

	// Normal decryption succeeds.
	got, err := DecodeFrame(wire, serverCipher)
	if err != nil {
		t.Fatalf("DecodeFrame failed: %v", err)
	}
	if !bytes.Equal(got.Payload, payload) || got.MsgID != 99 || got.Seq != 1 {
		t.Fatalf("decoded frame mismatch: %+v", got)
	}

	// Replay attack (same sequence number) MUST be rejected.
	if _, err := DecodeFrame(wire, serverCipher); err != ErrReplayDetected {
		t.Fatalf("expected ErrReplayDetected on replay, got %v", err)
	}

	// Header tampering (AAD verification) MUST be rejected.
	wire2, err := EncodeFrame(Frame{
		Type: MsgData, Flags: FlagJSON, MsgID: 100, Seq: 2, Payload: payload,
	}, clientCipher)
	if err != nil {
		t.Fatal(err)
	}
	wire2[6] ^= 0xFF // tamper MsgID in header
	if _, err := DecodeFrame(wire2, serverCipher); err != ErrAuthFailed {
		t.Fatalf("expected ErrAuthFailed on tampered header, got %v", err)
	}
}

func TestIntelligentZstdCompression(t *testing.T) {
	// 1. Small payload should NOT be compressed.
	small := []byte("short message")
	if out, ok := CompressIfBeneficial(small); ok || !bytes.Equal(out, small) {
		t.Fatal("small payload should bypass compression")
	}

	// 2. Pre-compressed JPEG bytes should NOT be compressed.
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("A"), 2048)...)
	if _, ok := CompressIfBeneficial(jpeg); ok {
		t.Fatal("JPEG payload should bypass compression")
	}

	// 3. Repetitive JSON payload >= 256 bytes SHOULD compress with major savings.
	jsonPayload := []byte(strings.Repeat(`{"pid":1234,"name":"worker","cpu":1.5,"mem":42000},`, 40))
	comp, ok := CompressIfBeneficial(jsonPayload)
	if !ok {
		t.Fatal("expected repetitive JSON payload to compress")
	}
	if len(comp) >= len(jsonPayload)/2 {
		t.Fatalf("expected >50%% compression on repetitive JSON, raw=%d comp=%d", len(jsonPayload), len(comp))
	}
	decomp, err := Decompress(comp)
	if err != nil || !bytes.Equal(decomp, jsonPayload) {
		t.Fatalf("decompress round-trip failed: err=%v", err)
	}
}

func TestAdaptiveBackoffBounds(t *testing.T) {
	b := NewBackoff(100*time.Millisecond, 2*time.Second)
	for i := 0; i < 12; i++ {
		d := b.Next()
		if d <= 0 || d > 2*time.Second {
			t.Fatalf("backoff out of bounds at step %d: %v", i, d)
		}
	}
	b.Reset()
	d := b.Next()
	if d > 100*time.Millisecond {
		t.Fatalf("expected reset backoff <= 100ms, got %v", d)
	}
}

func BenchmarkNDP2EncodeDecodeEncryptedZstd(b *testing.B) {
	cKP, _ := GenerateKeyPair()
	sKP, _ := GenerateKeyPair()
	ciphTx, _ := DeriveSessionCipher(cKP, sKP.Pub, "bench", true)
	ciphRx, _ := DeriveSessionCipher(sKP, cKP.Pub, "bench", false)
	raw := []byte(strings.Repeat(`{"pid":42,"name":"noduno-agent","cpu":2.4,"mem_mb":18.2,"user":"root"},`, 30))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 1; i <= b.N; i++ {
		payload, comp := CompressIfBeneficial(raw)
		flags := FlagJSON
		if comp {
			flags |= FlagCompressedZstd
		}
		wire, err := EncodeFrame(Frame{Type: MsgData, Flags: flags, Seq: uint64(i), Payload: payload}, ciphTx)
		if err != nil {
			b.Fatal(err)
		}
		f, err := DecodeFrame(wire, ciphRx)
		if err != nil {
			b.Fatal(err)
		}
		if f.Flags&FlagCompressedZstd != 0 {
			if _, err := Decompress(f.Payload); err != nil {
				b.Fatal(err)
			}
		}
	}
}
