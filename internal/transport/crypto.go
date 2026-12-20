package transport

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	// CipherSuiteName identifies the standard AEAD + key exchange algorithm in diagnostics.
	CipherSuiteName = "X25519-HKDF-SHA256-ChaCha20-Poly1305"
)

var (
	ErrReplayDetected = errors.New("transport: replay or out-of-window sequence detected")
	ErrAuthFailed     = errors.New("transport: AEAD authentication failed")
)

// KeyPair holds an ephemeral X25519 key pair for forward-secret session key establishment.
type KeyPair struct {
	priv *ecdh.PrivateKey
	Pub  []byte
}

// GenerateKeyPair creates a fresh ephemeral X25519 key pair using crypto/rand.
func GenerateKeyPair() (*KeyPair, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &KeyPair{priv: priv, Pub: priv.PublicKey().Bytes()}, nil
}

// SessionCipher provides authenticated ChaCha20-Poly1305 encryption with directional keys
// and a 64-frame sliding-window replay detector.
type SessionCipher struct {
	txAEAD   cipher.AEAD
	rxAEAD   cipher.AEAD
	txPrefix [4]byte
	rxPrefix [4]byte

	rxMu     sync.Mutex
	rxMaxSeq uint64
	rxBitmap uint64
}

// DeriveSessionCipher performs X25519 ECDH + HKDF-SHA256 key derivation with directional
// keys so client->server and server->client never share a key or nonce space.
func DeriveSessionCipher(local *KeyPair, peerPubBytes []byte, sessionContext string, initiator bool) (*SessionCipher, error) {
	peerPub, err := ecdh.X25519().NewPublicKey(peerPubBytes)
	if err != nil {
		return nil, fmt.Errorf("transport: invalid peer public key: %w", err)
	}
	shared, err := local.priv.ECDH(peerPub)
	if err != nil {
		return nil, fmt.Errorf("transport: ECDH failed: %w", err)
	}

	// Derive 72 bytes: c2sKey(32) || s2cKey(32) || c2sPrefix(4) || s2cPrefix(4).
	info := []byte("noduno-ndp2-v1:" + sessionContext)
	kdf := hkdf.New(sha256.New, shared, nil, info)
	material := make([]byte, 72)
	if _, err := io.ReadFull(kdf, material); err != nil {
		return nil, err
	}
	c2sKey, s2cKey := material[0:32], material[32:64]
	c2sPfx, s2cPfx := material[64:68], material[68:72]

	txKey, rxKey := s2cKey, c2sKey
	txPfx, rxPfx := s2cPfx, c2sPfx
	if initiator {
		txKey, rxKey = c2sKey, s2cKey
		txPfx, rxPfx = c2sPfx, s2cPfx
	}

	txAEAD, err := chacha20poly1305.New(txKey)
	if err != nil {
		return nil, err
	}
	rxAEAD, err := chacha20poly1305.New(rxKey)
	if err != nil {
		return nil, err
	}
	sc := &SessionCipher{txAEAD: txAEAD, rxAEAD: rxAEAD}
	copy(sc.txPrefix[:], txPfx)
	copy(sc.rxPrefix[:], rxPfx)
	return sc, nil
}

// Overhead returns the AEAD authentication tag size (16 bytes for Poly1305).
func (c *SessionCipher) Overhead() int {
	return c.txAEAD.Overhead()
}

// Seal encrypts plaintext with ChaCha20-Poly1305 using nonce = txPrefix(4) || seq(8) and binds aad.
func (c *SessionCipher) Seal(seq uint64, plaintext, aad []byte) ([]byte, error) {
	return c.SealTo(nil, seq, plaintext, aad)
}

// SealTo encrypts plaintext into dst[:0] (supporting in-place encryption when &dst[0] == &plaintext[0]
// and cap(dst) >= len(plaintext)+Overhead()), avoiding extra heap allocations.
func (c *SessionCipher) SealTo(dst []byte, seq uint64, plaintext, aad []byte) ([]byte, error) {
	var nonce [chacha20poly1305.NonceSize]byte
	copy(nonce[0:4], c.txPrefix[:])
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	return c.txAEAD.Seal(dst, nonce[:], plaintext, aad), nil
}

// Open verifies replay protection, authenticates aad, and decrypts ciphertext.
func (c *SessionCipher) Open(seq uint64, ciphertext, aad []byte) ([]byte, error) {
	return c.OpenTo(nil, seq, ciphertext, aad)
}

// OpenTo verifies replay protection and decrypts ciphertext into dst[:0] (supporting in-place
// decryption when &dst[0] == &ciphertext[0] with zero extra allocations).
func (c *SessionCipher) OpenTo(dst []byte, seq uint64, ciphertext, aad []byte) ([]byte, error) {
	if !c.checkReplay(seq) {
		return nil, ErrReplayDetected
	}
	var nonce [chacha20poly1305.NonceSize]byte
	copy(nonce[0:4], c.rxPrefix[:])
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	plain, err := c.rxAEAD.Open(dst, nonce[:], ciphertext, aad)
	if err != nil {
		return nil, ErrAuthFailed
	}
	return plain, nil
}

// checkReplay implements a 64-slot sliding-window anti-replay filter (RFC 6479 style).
func (c *SessionCipher) checkReplay(seq uint64) bool {
	if seq == 0 {
		return false
	}
	c.rxMu.Lock()
	defer c.rxMu.Unlock()
	if seq > c.rxMaxSeq {
		shift := seq - c.rxMaxSeq
		if shift >= 64 {
			c.rxBitmap = 1
		} else {
			c.rxBitmap = (c.rxBitmap << shift) | 1
		}
		c.rxMaxSeq = seq
		return true
	}
	diff := c.rxMaxSeq - seq
	if diff >= 64 {
		return false
	}
	mask := uint64(1) << diff
	if c.rxBitmap&mask != 0 {
		return false
	}
	c.rxBitmap |= mask
	return true
}

// TLSConfig builds a hardened TLS 1.3 client configuration with optional custom CA and mTLS certificates
// configured via NODUNO_TLS_CA, NODUNO_TLS_CERT, and NODUNO_TLS_KEY.
func TLSConfig() *tls.Config {
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
	}
	if caPath := os.Getenv("NODUNO_TLS_CA"); caPath != "" {
		if pem, err := os.ReadFile(caPath); err == nil {
			pool, _ := x509.SystemCertPool()
			if pool == nil {
				pool = x509.NewCertPool()
			}
			pool.AppendCertsFromPEM(pem)
			cfg.RootCAs = pool
		}
	}
	certPath, keyPath := os.Getenv("NODUNO_TLS_CERT"), os.Getenv("NODUNO_TLS_KEY")
	if certPath != "" && keyPath != "" {
		if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
			cfg.Certificates = []tls.Certificate{cert}
		}
	}
	return cfg
}
