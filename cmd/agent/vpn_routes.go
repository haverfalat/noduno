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

func nativeVPNRoutes(stream *client.Stream) {
	stream.SetReadLimit(64 << 10)
	_ = stream.SetReadDeadline(time.Now().Add(15 * time.Second))
	var req protocol.VPNRoutesFrame
	if err := stream.ReadJSON(&req); err != nil {
		return
	}
	_ = stream.SetReadDeadline(time.Time{})

	switch req.Kind {
	case "probe":
		host := strings.TrimSpace(req.TargetIP)
		if host == "" || req.TargetPort == 0 {
			_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "error", Error: "target IP and port are required"}, 5*time.Second)
			return
		}
		start := time.Now()
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(int(req.TargetPort))), 5*time.Second)
		if err != nil {
			_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "error", Error: err.Error()}, 5*time.Second)
			return
		}
		lat := time.Since(start).Milliseconds()
		_ = conn.Close()
		_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "ready", LatencyMs: lat}, 5*time.Second)
	case "connect":
		host := strings.TrimSpace(req.TargetIP)
		if host == "" || req.TargetPort == 0 {
			_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "error", Error: "target IP and port are required"}, 5*time.Second)
			return
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(int(req.TargetPort))), 5*time.Second)
		if err != nil {
			_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "error", Error: err.Error()}, 5*time.Second)
			return
		}
		defer conn.Close()
		tc, ok := conn.(*net.TCPConn)
		if !ok {
			_ = stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "error", Error: "non-TCP connection returned by dialer"}, 5*time.Second)
			return
		}
		if err := stream.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "ready"}, 5*time.Second); err != nil {
			return
		}
		_ = stream.RelayTCP(context.Background(), tc)
	default:
		response, err := vpnRoutes(req)
		if err != nil {
			response = protocol.VPNRoutesFrame{Kind: "error", Error: err.Error()}
		}
		_ = stream.WriteJSONTimeout(response, 10*time.Second)
	}
}
