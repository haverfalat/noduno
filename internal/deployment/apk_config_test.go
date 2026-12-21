package deployment

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func buildSyntheticSignedAPK() []byte {
	var buf bytes.Buffer
	// Fake ZIP entry payload
	buf.WriteString("PK\x03\x04fake-zip-entry-bytes")
	// Synthetic APK Signing Block with one v2 signature pair (ID 0x7109871a)
	var pair bytes.Buffer
	sigPayload := []byte("fake-v2-signature-blob")
	var hdr [12]byte
	binary.LittleEndian.PutUint64(hdr[0:8], uint64(4+len(sigPayload)))
	binary.LittleEndian.PutUint32(hdr[8:12], 0x7109871a)
	pair.Write(hdr[:])
	pair.Write(sigPayload)

	blockSize := uint64(pair.Len() + 24)
	var sz [8]byte
	binary.LittleEndian.PutUint64(sz[:], blockSize)
	buf.Write(sz[:])
	buf.Write(pair.Bytes())
	buf.Write(sz[:])
	buf.WriteString(apkSigBlockMagic)

	cdOffset := uint32(buf.Len())
	// Fake Central Directory
	buf.WriteString("PK\x01\x02fake-central-directory")
	// EOCD (22 bytes)
	var eocd [22]byte
	binary.LittleEndian.PutUint32(eocd[0:4], zipEOCDSignature)
	binary.LittleEndian.PutUint32(eocd[16:20], cdOffset)
	buf.Write(eocd[:])
	return buf.Bytes()
}

func TestAPKSigningBlockConfigRoundtrip(t *testing.T) {
	base := buildSyntheticSignedAPK()
	if _, ok := ReadAPKEmbeddedConfig(base); ok {
		t.Fatal("expected no config in unstamped APK")
	}

	want := EmbeddedConfig{
		Server:  "https://noduno.example.com",
		Token:   "grp-secret-123",
		Version: "1.0.6",
	}
	stamped, err := StampAPKConfig(base, want)
	if err != nil {
		t.Fatalf("StampAPKConfig: %v", err)
	}
	got, ok := ReadAPKEmbeddedConfig(stamped)
	if !ok {
		t.Fatal("ReadAPKEmbeddedConfig returned false")
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// Re-stamping should replace cleanly without duplicating.
	want2 := EmbeddedConfig{
		Server:  "https://other.example.com",
		Token:   "grp-secret-999",
		Version: "1.0.7",
	}
	stamped2, err := StampAPKConfig(stamped, want2)
	if err != nil {
		t.Fatalf("re-stamp: %v", err)
	}
	got2, ok := ReadAPKEmbeddedConfig(stamped2)
	if !ok || got2 != want2 {
		t.Fatalf("after re-stamp got %+v (ok=%v), want %+v", got2, ok, want2)
	}
}
