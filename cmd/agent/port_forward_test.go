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

func TestVPNRoutesProbeAndConnect(t *testing.T) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	// Probe
	probeStream := remoteConnection(t, nativeVPNRoutes)
	if err := probeStream.WriteJSON(protocol.VPNRoutesFrame{Kind: "probe", TargetIP: "127.0.0.1", TargetPort: port}); err != nil {
		t.Fatal(err)
	}
	var probeReply protocol.VPNRoutesFrame
	if err := probeStream.ReadJSON(&probeReply); err != nil || probeReply.Kind != "ready" {
		t.Fatalf("vpn probe: %+v, %v", probeReply, err)
	}

	// Drain probe connection
	if c, err := ln.Accept(); err == nil {
		_ = c.Close()
	}

	// Connect + echo
	done := make(chan error, 1)
	go func() {
		conn, err := ln.AcceptTCP()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		buf, err := io.ReadAll(conn)
		if err == nil {
			_, err = conn.Write(append([]byte("vpn:"), buf...))
		}
		done <- err
	}()

	connStream := remoteConnection(t, nativeVPNRoutes)
	if err := connStream.WriteJSON(protocol.VPNRoutesFrame{Kind: "connect", TargetIP: "127.0.0.1", TargetPort: port}); err != nil {
		t.Fatal(err)
	}
	var ready protocol.VPNRoutesFrame
	if err := connStream.ReadJSON(&ready); err != nil || ready.Kind != "ready" {
		t.Fatalf("vpn connect ready: %+v, %v", ready, err)
	}

	localLn, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer localLn.Close()
	clientConn, err := net.DialTCP("tcp4", nil, localLn.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer clientConn.Close()
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))
	tunnelConn, err := localLn.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer tunnelConn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	relayErr := make(chan error, 1)
	go func() { relayErr <- connStream.RelayTCP(ctx, tunnelConn) }()

	msg := []byte("cidr-hello")
	if _, err := clientConn.Write(msg); err != nil {
		t.Fatal(err)
	}
	if err := clientConn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(clientConn)
	if err != nil || string(got) != "vpn:cidr-hello" {
		t.Fatalf("vpn reply %q: %v", string(got), err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-relayErr; err != nil {
		t.Fatal(err)
	}
}

func TestPortForwardAndVPNRoutesIPv6(t *testing.T) {
	ln, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	// Port forward over IPv6
	pfStream := remoteConnection(t, nativePortForward)
	if err := pfStream.WriteJSON(protocol.PortForwardFrame{Kind: "open", Host: "::1", Port: port}); err != nil {
		t.Fatal(err)
	}
	var pfReply protocol.PortForwardFrame
	if err := pfStream.ReadJSON(&pfReply); err != nil || pfReply.Kind != "ready" {
		t.Fatalf("IPv6 port forward: %+v, %v", pfReply, err)
	}
	if c, err := ln.Accept(); err == nil {
		_ = c.Close()
	}

	// VPN routes probe over IPv6
	vpnStream := remoteConnection(t, nativeVPNRoutes)
	if err := vpnStream.WriteJSON(protocol.VPNRoutesFrame{Kind: "probe", TargetIP: "::1", TargetPort: port}); err != nil {
		t.Fatal(err)
	}
	var vpnReply protocol.VPNRoutesFrame
	if err := vpnStream.ReadJSON(&vpnReply); err != nil || vpnReply.Kind != "ready" {
		t.Fatalf("IPv6 vpn probe: %+v, %v", vpnReply, err)
	}
	if c, err := ln.Accept(); err == nil {
		_ = c.Close()
	}
}
