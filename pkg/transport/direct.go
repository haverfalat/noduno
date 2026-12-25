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

type DirectOffer struct {
	Type   string   `json:"type"`
	Addrs  []string `json:"addrs"`
	PubKey string   `json:"pub_key"`
	Token  string   `json:"token"`
}

type DirectReply struct {
	Type     string `json:"type"`
	Accepted bool   `json:"accepted"`
	Route    string `json:"route,omitempty"`
}

func GenerateDirectToken() ([]byte, error) {
	tok := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, tok); err != nil {
		return nil, err
	}
	return tok, nil
}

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

func ConfigureDirectTCP(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetReadBuffer(4 << 20)
		_ = tc.SetWriteBuffer(4 << 20)
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(15 * time.Second)
	}
}

func DirectServerHandshake(conn net.Conn, serverKP *KeyPair, expectedToken []byte, timeout time.Duration) (*SessionCipher, error) {
	ConfigureDirectTCP(conn)
	_ = conn.SetDeadline(time.Now().Add(timeout))
	defer conn.SetDeadline(time.Time{})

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

func EncodeDirectOffer(addrs []string, pubKey, token []byte) DirectOffer {
	return DirectOffer{
		Type:   "direct_offer",
		Addrs:  addrs,
		PubKey: base64.StdEncoding.EncodeToString(pubKey),
		Token:  base64.StdEncoding.EncodeToString(token),
	}
}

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
