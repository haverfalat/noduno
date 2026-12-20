package transport

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestDirectHandshakeAndAEADRoundTrip(t *testing.T) {
	serverKP, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	token, err := GenerateDirectToken()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srvCipherCh := make(chan *SessionCipher, 1)
	srvErrCh := make(chan error, 1)
	srvConnCh := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			srvErrCh <- err
			return
		}
		cipher, err := DirectServerHandshake(c, serverKP, token, 2*time.Second)
		if err != nil {
			c.Close()
			srvErrCh <- err
			return
		}
		srvConnCh <- c
		srvCipherCh <- cipher
	}()

	cliConn, cliCipher, rtt, err := DirectClientHandshake(ln.Addr().String(), serverKP.Pub, token, 2*time.Second)
	if err != nil {
		t.Fatalf("DirectClientHandshake failed: %v", err)
	}
	defer cliConn.Close()
	if rtt <= 0 {
		t.Fatalf("expected positive RTT, got %v", rtt)
	}

	var srvConn net.Conn
	var srvCipher *SessionCipher
	select {
	case err := <-srvErrCh:
		t.Fatalf("server handshake error: %v", err)
	case srvConn = <-srvConnCh:
		defer srvConn.Close()
		srvCipher = <-srvCipherCh
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server handshake")
	}

	// Verify directional AEAD encryption on NDP2 frames over the direct connection.
	payload := bytes.Repeat([]byte("noduno-direct-lan-payload-"), 128)
	wire, err := EncodeFrame(Frame{
		Version: ProtocolVersion,
		Type:    MsgStreamChunk,
		Flags:   FlagBinary,
		Seq:     1,
		Payload: payload,
	}, cliCipher)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeFrame(wire, srvCipher)
	if err != nil {
		t.Fatalf("DecodeFrame with server cipher failed: %v", err)
	}
	if !bytes.Equal(decoded.Payload, payload) {
		t.Fatalf("payload mismatch")
	}
}

func TestDirectHandshakeRejectsBadToken(t *testing.T) {
	serverKP, _ := GenerateKeyPair()
	token, _ := GenerateDirectToken()
	badToken, _ := GenerateDirectToken()

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	errCh := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer c.Close()
		_, err = DirectServerHandshake(c, serverKP, token, time.Second)
		errCh <- err
	}()

	_, _, _, cliErr := DirectClientHandshake(ln.Addr().String(), serverKP.Pub, badToken, time.Second)
	if cliErr == nil {
		t.Fatal("expected client handshake to fail with wrong token")
	}
	if srvErr := <-errCh; srvErr == nil {
		t.Fatal("expected server handshake to reject wrong token")
	}
}

func BenchmarkDirectAEADFrame256KB(b *testing.B) {
	kpA, _ := GenerateKeyPair()
	kpB, _ := GenerateKeyPair()
	cA, _ := DeriveSessionCipher(kpA, kpB.Pub, "bench", true)
	cB, _ := DeriveSessionCipher(kpB, kpA.Pub, "bench", false)
	payload := make([]byte, 256<<10)
	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wire, err := EncodeFrame(Frame{
			Version: ProtocolVersion,
			Type:    MsgFileChunk,
			Flags:   FlagBinary,
			Seq:     uint64(i + 1),
			Payload: payload,
		}, cA)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := DecodeFrame(wire, cB); err != nil {
			b.Fatal(err)
		}
	}
}
