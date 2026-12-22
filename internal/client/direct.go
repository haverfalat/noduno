package client

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"sync"
	"time"

	"github.com/fasthttp/websocket"
	"noduno/internal/transport"
)

func directDisabled() bool {
	return os.Getenv("NODUNO_DISABLE_DIRECT") == "1"
}

func (s *Stream) writeHandshake(v any, timeout time.Duration) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if timeout > 0 {
		_ = s.Conn.SetWriteDeadline(time.Now().Add(timeout))
		defer s.Conn.SetWriteDeadline(time.Time{})
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wire, err := transport.EncodeFrame(transport.Frame{
		Version: transport.ProtocolVersion,
		Type:    transport.MsgHandshake,
		Flags:   transport.FlagJSON,
		Seq:     s.txSeq.Add(1),
		Payload: raw,
	}, nil)
	if err != nil {
		return err
	}
	return s.Conn.WriteMessage(websocket.BinaryMessage, wire)
}

func (s *Stream) readDirectSignal() (string, bool) {
	raw, err := s.readChunkMessage()
	if err != nil {
		return "", false
	}
	if !transport.IsNDP2(raw) {
		s.pushUnread(raw)
		return "", false
	}
	frame, err := transport.DecodeFrame(raw, nil)
	if err != nil || frame.Type != transport.MsgHandshake {
		s.pushUnread(raw)
		return "", false
	}
	var sig struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(frame.Payload, &sig); err != nil {
		s.pushUnread(raw)
		return "", false
	}
	return sig.Type, true
}

// ServeDirectUpgrade (agent side) waits for the deterministic API pairing signal ("direct_go" / "direct_no"),
// then offers an ephemeral, mutually authenticated X25519+ChaCha20-Poly1305 direct TCP path.
// If the admin connects directly, the stream atomically switches to direct encrypted TCP and frees the API relay.
// Otherwise, it continues seamlessly on Relay with zero read-timeout corruption.
func (s *Stream) ServeDirectUpgrade() bool {
	if !s.ndp2 || !s.directCapable || directDisabled() {
		return false
	}
	sig, ok := s.readDirectSignal()
	if !ok || sig != "direct_go" {
		return false
	}

	kp, err := transport.GenerateKeyPair()
	if err != nil {
		return false
	}
	token, err := transport.GenerateDirectToken()
	if err != nil {
		return false
	}
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		ln, err = net.Listen("tcp4", "0.0.0.0:0")
	}
	if err != nil {
		_ = s.writeHandshake(transport.DirectOffer{Type: "direct_offer"}, time.Second)
		return false
	}
	port := ln.Addr().(*net.TCPAddr).Port
	addrs := transport.LocalDirectAddrs(port)

	type accepted struct {
		conn   net.Conn
		cipher *transport.SessionCipher
	}
	directCh := make(chan accepted, 1)
	stopAccept := make(chan struct{})
	closeListener := sync.OnceFunc(func() {
		close(stopAccept)
		_ = ln.Close()
	})
	defer closeListener()

	// Accept at most one authenticated peer within 2.5s (covers Wi-Fi/Ethernet ARP + VLAN hops).
	go func() {
		defer closeListener()
		_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(2500 * time.Millisecond))
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			cipher, err := transport.DirectServerHandshake(conn, kp, token, 1100*time.Millisecond)
			if err != nil {
				_ = conn.Close()
				select {
				case <-stopAccept:
					return
				default:
					continue
				}
			}
			select {
			case directCh <- accepted{conn: conn, cipher: cipher}:
			default:
				_ = conn.Close()
			}
			return
		}
	}()

	offer := transport.EncodeDirectOffer(addrs, kp.Pub, token)
	if err := s.writeHandshake(offer, 2*time.Second); err != nil {
		return false
	}

	// Because both sides received "direct_go", the admin is guaranteed to send DirectReply.
	raw, err := s.readChunkMessage()
	if err != nil {
		return false
	}
	if !transport.IsNDP2(raw) {
		s.pushUnread(raw)
		return false
	}
	frame, err := transport.DecodeFrame(raw, nil)
	if err != nil || frame.Type != transport.MsgHandshake {
		s.pushUnread(raw)
		return false
	}
	var reply transport.DirectReply
	if err := json.Unmarshal(frame.Payload, &reply); err != nil || reply.Type != "direct_reply" || !reply.Accepted {
		transport.Global.RecordDirectFallback()
		return false
	}

	select {
	case peer := <-directCh:
		route := reply.Route
		if route == "" {
			route = transport.ClassifyDirectRoute(peer.conn.RemoteAddr().String())
		}
		s.mu.Lock()
		s.direct = peer.conn
		s.directReader = bufio.NewReaderSize(peer.conn, 512<<10)
		s.cipher = peer.cipher
		s.route = route
		s.txSeq.Store(0)
		s.mu.Unlock()
		transport.Global.RecordRelayClosed()
		transport.Global.RecordDirectUpgrade(0)
		_ = s.Conn.Close()
		return true
	case <-time.After(500 * time.Millisecond):
		transport.Global.RecordDirectFallback()
		return false
	}
}

// TryDirectUpgrade (admin side) waits for the deterministic API pairing signal ("direct_go" / "direct_no"),
// receives the agent's DirectOffer, races candidate LAN/P2P addresses with X25519+ChaCha20-Poly1305 AEAD,
// and promotes the stream to the fastest direct path. Falls back seamlessly to Relay when behind NAT.
func (s *Stream) TryDirectUpgrade() bool {
	if !s.ndp2 || !s.directCapable || directDisabled() {
		return false
	}
	sig, ok := s.readDirectSignal()
	if !ok || sig != "direct_go" {
		return false
	}

	// Both sides received "direct_go", so the agent is guaranteed to send DirectOffer.
	raw, err := s.readChunkMessage()
	if err != nil {
		return false
	}
	if !transport.IsNDP2(raw) {
		s.pushUnread(raw)
		return false
	}
	frame, err := transport.DecodeFrame(raw, nil)
	if err != nil || frame.Type != transport.MsgHandshake {
		s.pushUnread(raw)
		return false
	}
	var offer transport.DirectOffer
	if err := json.Unmarshal(frame.Payload, &offer); err != nil {
		_ = s.writeHandshake(transport.DirectReply{Type: "direct_reply", Accepted: false}, time.Second)
		return false
	}
	serverPub, token, err := transport.DecodeDirectOffer(offer)
	if err != nil {
		_ = s.writeHandshake(transport.DirectReply{Type: "direct_reply", Accepted: false}, time.Second)
		transport.Global.RecordDirectFallback()
		return false
	}

	type dialResult struct {
		conn   net.Conn
		cipher *transport.SessionCipher
		rtt    time.Duration
		addr   string
	}
	winCh := make(chan dialResult, len(offer.Addrs))
	var wg sync.WaitGroup
	for _, addr := range offer.Addrs {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			conn, cipher, rtt, err := transport.DirectClientHandshake(target, serverPub, token, 1100*time.Millisecond)
			if err != nil {
				return
			}
			winCh <- dialResult{conn: conn, cipher: cipher, rtt: rtt, addr: target}
		}(addr)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	var winner *dialResult
	select {
	case res := <-winCh:
		winner = &res
	case <-done:
		select {
		case res := <-winCh:
			winner = &res
		default:
		}
	case <-time.After(1200 * time.Millisecond):
	}

	go func() {
		<-done
		for {
			select {
			case extra := <-winCh:
				_ = extra.conn.Close()
			default:
				return
			}
		}
	}()

	if winner == nil {
		_ = s.writeHandshake(transport.DirectReply{Type: "direct_reply", Accepted: false}, time.Second)
		transport.Global.RecordDirectFallback()
		return false
	}

	route := transport.ClassifyDirectRoute(winner.addr)
	if err := s.writeHandshake(transport.DirectReply{Type: "direct_reply", Accepted: true, Route: route}, time.Second); err != nil {
		_ = winner.conn.Close()
		transport.Global.RecordDirectFallback()
		return false
	}

	s.mu.Lock()
	s.direct = winner.conn
	s.directReader = bufio.NewReaderSize(winner.conn, 512<<10)
	s.cipher = winner.cipher
	s.route = route
	s.directRTT = winner.rtt
	s.txSeq.Store(0)
	s.mu.Unlock()
	transport.Global.RecordRelayClosed()
	transport.Global.RecordDirectUpgrade(winner.rtt)
	_ = s.Conn.Close()
	return true
}
