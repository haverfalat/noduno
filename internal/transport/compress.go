package transport

import (
	"bytes"
	"errors"
	"sync"

	"github.com/klauspost/compress/zstd"
)

const (
	// MinCompressBytes avoids wasting CPU compressing tiny frames.
	MinCompressBytes = 256

	// MaxDecompressedBytes prevents decompression bombs (32 MiB hard cap).
	MaxDecompressedBytes = 32 << 20

	// CompressionAlgoName identifies the negotiated compression algorithm.
	CompressionAlgoName = "zstd"
)

var (
	ErrDecompressionBomb = errors.New("transport: decompressed payload exceeds safety limit")

	zstdOnce sync.Once
	zstdEnc  *zstd.Encoder
	zstdDec  *zstd.Decoder
)

func initZstd() {
	zstdOnce.Do(func() {
		var err error
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest))
		if err != nil {
			panic(err)
		}
		zstdDec, err = zstd.NewReader(nil,
			zstd.WithDecoderMaxMemory(MaxDecompressedBytes),
			zstd.WithDecoderMaxWindow(8<<20),
		)
		if err != nil {
			panic(err)
		}
	})
}

// isPreCompressed detects common already-compressed binary headers (JPEG, PNG, ZIP, GZIP, ZSTD, WebP).
func isPreCompressed(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	switch {
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF: // JPEG
		return true
	case b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47: // PNG
		return true
	case b[0] == 0x50 && b[1] == 0x4B && b[2] == 0x03 && b[3] == 0x04: // ZIP
		return true
	case b[0] == 0x1F && b[1] == 0x8B: // GZIP
		return true
	case b[0] == 0x28 && b[1] == 0xB5 && b[2] == 0x2F && b[3] == 0xFD: // ZSTD
		return true
	case len(b) >= 12 && bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return true
	}
	return false
}

// CompressIfBeneficial applies Zstandard compression only when payload >= MinCompressBytes,
// is not already compressed, and yields at least 10% size reduction.
func CompressIfBeneficial(raw []byte) (out []byte, compressed bool) {
	if len(raw) < MinCompressBytes || isPreCompressed(raw) {
		return raw, false
	}
	initZstd()
	enc := zstdEnc.EncodeAll(raw, make([]byte, 0, len(raw)/2))
	// Require at least 10% savings to justify decompression cost on the receiver.
	if len(enc) >= (len(raw)*9)/10 {
		return raw, false
	}
	return enc, true
}

// Decompress safely decompresses a Zstandard payload while enforcing MaxDecompressedBytes.
func Decompress(enc []byte) ([]byte, error) {
	initZstd()
	out, err := zstdDec.DecodeAll(enc, nil)
	if err != nil {
		return nil, err
	}
	if len(out) > MaxDecompressedBytes {
		return nil, ErrDecompressionBomb
	}
	return out, nil
}
