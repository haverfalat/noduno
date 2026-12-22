package transport

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	RouteRelay     = "Relay"
	RouteDirectLAN = "Direct LAN"
	RouteDirectP2P = "Direct P2P"
)

var (
	directHelloMagic = [4]byte{'N', 'D', 'D', 'R'}
	directAckMagic   = [4]byte{'N', 'D', 'O', 'K'}
)

// DirectOffer is sent by the agent over the authenticated API WebSocket control channel
// to offer an ephemeral, mutually authenticated X25519+ChaCha20-Poly1305 direct TCP upgrade.
type DirectOffer struct {
	Type   string   `json:"type"` // "direct_offer"
	Addrs  []string `json:"addrs"`
	PubKey string   `json:"pub_key"` // base64 raw 32-byte X25519 public key
	Token  string   `json:"token"`   // base64 raw 32-byte per-session auth token
}

// DirectReply is sent by the admin over the API WebSocket control channel to confirm
// whether the direct path succeeded or to continue on the API relay.
type DirectReply struct {
	Type     string `json:"type"` // "direct_reply"
	Accepted bool   `json:"accepted"`
	Route    string `json:"route,omitempty"`
}

// GenerateDirectToken returns a cryptographically random 32-byte session authentication token.
func GenerateDirectToken() ([]byte, error) {
	tok := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, tok); err != nil {
		return nil, err
	}
	return tok, nil
}

// LocalDirectAddrs enumerates local candidate host:port addresses ordered for fastest LAN/P2P reachability:
// private RFC1918 LAN IPv4 addresses first, then global IPv4, then loopback for same-host sessions.
func LocalDirectAddrs(port int) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	}
	var lan, pub []string
	seen := make(map[string]bool)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLower := strings.ToLower(iface.Name)
		if strings.HasPrefix(nameLower, "docker") || strings.HasPrefix(nameLower, "br-") || strings.HasPrefix(nameLower, "veth") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				ip = ip4
			}
			s := ip.String()
			if seen[s] {
				continue
			}
			seen[s] = true
			hp := net.JoinHostPort(s, strconv.Itoa(port))
			if ip.IsPrivate() {
				lan = append(lan, hp)
			} else {
				pub = append(pub, hp)
			}
		}
	}
	sort.Strings(lan)
	sort.Strings(pub)
	out := make([]string, 0, len(lan)+len(pub)+1)
	out = append(out, lan...)
	out = append(out, pub...)
	out = append(out, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	return out
}

// ClassifyDirectRoute returns RouteDirectLAN for loopback/private RFC1918 addresses and RouteDirectP2P otherwise.
func ClassifyDirectRoute(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return RouteDirectP2P
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return RouteDirectP2P
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return RouteDirectLAN
	}
	return RouteDirectP2P
}

// ConfigureDirectTCP tunes a direct TCP socket for low-latency interactive streaming and high-throughput transfers.
func ConfigureDirectTCP(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetReadBuffer(4 << 20)
		_ = tc.SetWriteBuffer(4 << 20)
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(15 * time.Second)
	}
}

// DirectServerHandshake authenticates an incoming direct TCP peer using the per-session token
// and derives an end-to-end X25519+HKDF-SHA256+ChaCha20-Poly1305 SessionCipher.
func DirectServerHandshake(conn net.Conn, serverKP *KeyPair, expectedToken []byte, timeout time.Duration) (*SessionCipher, error) {
	ConfigureDirectTCP(conn)
	_ = conn.SetDeadline(time.Now().Add(timeout))
	defer conn.SetDeadline(time.Time{})

	// Client sends: [4B magic "NDDR" | 32B token | 32B clientPubKey] = 68 bytes.
	var hello [68]byte
	if _, err := io.ReadFull(conn, hello[:]); err != nil {
		return nil, err
	}
	if hello[0] != directHelloMagic[0] || hello[1] != directHelloMagic[1] ||
		hello[2] != directHelloMagic[2] || hello[3] != directHelloMagic[3] {
		return nil, errors.New("direct: invalid hello magic")
	}
	if subtle.ConstantTimeCompare(hello[4:36], expectedToken) != 1 {
		return nil, errors.New("direct: invalid session token")
	}
	clientPub := hello[36:68]
	cipher, err := DeriveSessionCipher(serverKP, clientPub, base64.StdEncoding.EncodeToString(expectedToken), false)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(directAckMagic[:]); err != nil {
		return nil, err
	}
	return cipher, nil
}

// DirectClientHandshake connects to a candidate address, authenticates with the session token,
// derives the X25519+ChaCha20-Poly1305 SessionCipher, and measures the direct 1-RTT latency.
func DirectClientHandshake(addr string, serverPub, token []byte, timeout time.Duration) (net.Conn, *SessionCipher, time.Duration, error) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, nil, 0, err
	}
	ConfigureDirectTCP(conn)
	kp, err := GenerateKeyPair()
	if err != nil {
		conn.Close()
		return nil, nil, 0, err
	}
	cipher, err := DeriveSessionCipher(kp, serverPub, base64.StdEncoding.EncodeToString(token), true)
	if err != nil {
		conn.Close()
		return nil, nil, 0, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	var hello [68]byte
	copy(hello[0:4], directHelloMagic[:])
	copy(hello[4:36], token)
	copy(hello[36:68], kp.Pub)

	hsStart := time.Now()
	if _, err := conn.Write(hello[:]); err != nil {
		conn.Close()
		return nil, nil, 0, err
	}
	var ack [4]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		conn.Close()
		return nil, nil, 0, err
	}
	if ack != directAckMagic {
		conn.Close()
		return nil, nil, 0, fmt.Errorf("direct: unexpected ack")
	}
	_ = conn.SetDeadline(time.Time{})
	rtt := time.Since(hsStart)
	if rtt <= 0 {
		rtt = time.Since(start)
	}
	return conn, cipher, rtt, nil
}

// EncodeDirectOffer builds a DirectOffer payload for JSON transport over the authenticated control channel.
func EncodeDirectOffer(addrs []string, pubKey, token []byte) DirectOffer {
	return DirectOffer{
		Type:   "direct_offer",
		Addrs:  addrs,
		PubKey: base64.StdEncoding.EncodeToString(pubKey),
		Token:  base64.StdEncoding.EncodeToString(token),
	}
}

// DecodeDirectOffer validates and extracts raw public key and token bytes from a DirectOffer.
func DecodeDirectOffer(o DirectOffer) (pubKey, token []byte, err error) {
	if o.Type != "direct_offer" || len(o.Addrs) == 0 {
		return nil, nil, errors.New("direct: invalid offer")
	}
	pubKey, err = base64.StdEncoding.DecodeString(o.PubKey)
	if err != nil || len(pubKey) != 32 {
		return nil, nil, errors.New("direct: invalid public key")
	}
	token, err = base64.StdEncoding.DecodeString(o.Token)
	if err != nil || len(token) != 32 {
		return nil, nil, errors.New("direct: invalid token")
	}
	return pubKey, token, nil
}
