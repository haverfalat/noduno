package main

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativePortForward(stream *client.Stream) {
	stream.SetReadLimit(64 << 10)
	_ = stream.SetReadDeadline(time.Now().Add(10 * time.Second))
	var open protocol.PortForwardFrame
	if err := stream.ReadJSON(&open); err != nil || open.Kind != "open" || open.Port == 0 {
		return
	}
	_ = stream.SetReadDeadline(time.Time{})
	dial := net.Dialer{Timeout: 5 * time.Second}
	host := strings.TrimSpace(open.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := strconv.Itoa(int(open.Port))
	conn, err := dial.Dial("tcp", net.JoinHostPort(host, port))
	if err != nil {
		_ = stream.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "error", Error: err.Error()}, 5*time.Second)
		return
	}
	defer conn.Close()
	tc, ok := conn.(*net.TCPConn)
	if !ok {
		_ = stream.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "error", Error: "non-TCP connection returned by dialer"}, 5*time.Second)
		return
	}
	if err := stream.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "ready"}, 5*time.Second); err != nil {
		return
	}
	_ = stream.RelayTCP(context.Background(), tc)
}
