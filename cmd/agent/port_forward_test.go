package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"noduno/internal/protocol"
)

func TestPortForwardLoopback(t *testing.T) {
	listen := func() *net.TCPListener {
		t.Helper()
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	service := listen()
	serviceResult := make(chan error, 1)
	go func() {
		conn, err := service.AcceptTCP()
		if err != nil {
			serviceResult <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		request, err := io.ReadAll(conn)
		if err == nil {
			_, err = conn.Write(append([]byte("reply:"), request...))
		}
		serviceResult <- err
	}()

	stream := remoteConnection(t, nativePortForward)
	if err := stream.WriteJSON(protocol.PortForwardFrame{Kind: "open", Port: uint16(service.Addr().(*net.TCPAddr).Port)}); err != nil {
		t.Fatal(err)
	}
	var reply protocol.PortForwardFrame
	if err := stream.ReadJSON(&reply); err != nil || reply.Kind != "ready" {
		t.Fatalf("forward setup: %+v, %v", reply, err)
	}

	local := listen()
	app, err := net.DialTCP("tcp4", nil, local.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	_ = app.SetDeadline(time.Now().Add(5 * time.Second))
	tunnel, err := local.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- stream.RelayTCP(ctx, tunnel) }()

	payload := bytes.Repeat([]byte{0x00, 0xf1, 0x7f}, 33000)
	if _, err := app.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := app.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(app)
	if err != nil || !bytes.Equal(got, append([]byte("reply:"), payload...)) {
		t.Fatalf("forwarded reply length %d: %v", len(got), err)
	}
	if err := <-serviceResult; err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}
