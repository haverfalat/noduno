package network

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (b *Handler) openVPNStream(ctx context.Context, deviceID int64, ip string, port uint16) (*client.Stream, func() bool, error) {
	st, err := b.API.OpenSession(deviceID, protocol.VPNRoutesSession)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { st.Close() })
	st.SetReadLimit(64 << 10)
	if err := st.WriteJSONTimeout(protocol.VPNRoutesFrame{Kind: "connect", TargetIP: ip, TargetPort: port}, 10*time.Second); err != nil {
		stop()
		st.Close()
		return nil, nil, err
	}
	var rep protocol.VPNRoutesFrame
	_ = st.SetReadDeadline(time.Now().Add(20 * time.Second))
	if err := st.ReadJSON(&rep); err != nil {
		stop()
		st.Close()
		return nil, nil, err
	}
	if rep.Kind != "ready" {
		stop()
		st.Close()
		return nil, nil, fmt.Errorf("device connection failed: %s", rep.Error)
	}
	_ = st.SetReadDeadline(time.Time{})
	return st, stop, nil
}

func (b *Handler) relayVPNTarget(ctx context.Context, deviceID int64, ip string, port uint16, conn *net.TCPConn) {
	defer conn.Close()
	st, stop, err := b.openVPNStream(ctx, deviceID, ip, port)
	if err != nil {
		return
	}
	defer stop()
	defer st.Close()
	_ = st.RelayTCP(ctx, conn)
}

func (b *Handler) handleVPNProxyConn(ctx context.Context, deviceID int64, conn *net.TCPConn, allowed func(string) bool) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	first, err := br.Peek(1)
	if err != nil || len(first) == 0 {
		return
	}
	if first[0] == 0x05 {
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		methods := make([]byte, int(hdr[1]))
		if _, err := io.ReadFull(br, methods); err != nil {
			return
		}
		_, _ = conn.Write([]byte{0x05, 0x00})

		var req [4]byte
		if _, err := io.ReadFull(br, req[:]); err != nil || req[1] != 0x01 {
			_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		var host string
		switch req[3] {
		case 0x01:
			var ip [4]byte
			if _, err := io.ReadFull(br, ip[:]); err != nil {
				return
			}
			host = net.IP(ip[:]).String()
		case 0x03:
			l, err := br.ReadByte()
			if err != nil {
				return
			}
			d := make([]byte, int(l))
			if _, err := io.ReadFull(br, d); err != nil {
				return
			}
			host = string(d)
		case 0x04:
			var ip [16]byte
			if _, err := io.ReadFull(br, ip[:]); err != nil {
				return
			}
			host = net.IP(ip[:]).String()
		default:
			_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		var pb [2]byte
		if _, err := io.ReadFull(br, pb[:]); err != nil {
			return
		}
		port := binary.BigEndian.Uint16(pb[:])
		if !allowed(host) {
			_, _ = conn.Write([]byte{0x05, 0x02, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		st, stop, err := b.openVPNStream(ctx, deviceID, host, port)
		if err != nil {
			_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		defer stop()
		defer st.Close()
		if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
			return
		}
		flushBufferedAndRelay(ctx, st, conn, br)
		return
	}

	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		_, _ = io.WriteString(conn, "HTTP/1.1 405 Method Not Allowed\r\n\r\n")
		return
	}
	host, portStr, err := net.SplitHostPort(req.Host)
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
		return
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 || !allowed(host) {
		_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	st, stop, err := b.openVPNStream(ctx, deviceID, host, uint16(p))
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	defer stop()
	defer st.Close()
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	flushBufferedAndRelay(ctx, st, conn, br)
}

func flushBufferedAndRelay(ctx context.Context, st *client.Stream, conn *net.TCPConn, br *bufio.Reader) {
	for br.Buffered() > 0 {
		n := br.Buffered()
		if n > protocol.PortForwardChunkSize {
			n = protocol.PortForwardChunkSize
		}
		chunk := make([]byte, n)
		read, err := br.Read(chunk)
		if read > 0 {
			if werr := st.WriteJSONTimeout(protocol.PortForwardFrame{Kind: "data", Data: chunk[:read]}, 10*time.Second); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
	_ = st.RelayTCP(ctx, conn)
}
