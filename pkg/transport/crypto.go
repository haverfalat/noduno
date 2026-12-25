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
	CipherSuiteName = "X25519-HKDF-SHA256-ChaCha20-Poly1305"
)

var (
	ErrReplayDetected = errors.New("transport: replay or out-of-window sequence detected")
	ErrAuthFailed     = errors.New("transport: AEAD authentication failed")
)

type KeyPair struct {
	priv *ecdh.PrivateKey
	Pub  []byte
}

func GenerateKeyPair() (*KeyPair, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &KeyPair{priv: priv, Pub: priv.PublicKey().Bytes()}, nil
}

type SessionCipher struct {
	txAEAD   cipher.AEAD
	rxAEAD   cipher.AEAD
	txPrefix [4]byte
	rxPrefix [4]byte

	rxMu     sync.Mutex
	rxMaxSeq uint64
	rxBitmap uint64
}

func DeriveSessionCipher(local *KeyPair, peerPubBytes []byte, sessionContext string, initiator bool) (*SessionCipher, error) {
	peerPub, err := ecdh.X25519().NewPublicKey(peerPubBytes)
	if err != nil {
		return nil, fmt.Errorf("transport: invalid peer public key: %w", err)
	}
	shared, err := local.priv.ECDH(peerPub)
	if err != nil {
		return nil, fmt.Errorf("transport: ECDH failed: %w", err)
	}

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

func (c *SessionCipher) Overhead() int {
	return c.txAEAD.Overhead()
}

func (c *SessionCipher) Seal(seq uint64, plaintext, aad []byte) ([]byte, error) {
	return c.SealTo(nil, seq, plaintext, aad)
}

func (c *SessionCipher) SealTo(dst []byte, seq uint64, plaintext, aad []byte) ([]byte, error) {
	var nonce [chacha20poly1305.NonceSize]byte
	copy(nonce[0:4], c.txPrefix[:])
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	return c.txAEAD.Seal(dst, nonce[:], plaintext, aad), nil
}

func (c *SessionCipher) Open(seq uint64, ciphertext, aad []byte) ([]byte, error) {
	return c.OpenTo(nil, seq, ciphertext, aad)
}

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
