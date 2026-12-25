package transport

import (
	"bytes"
	"errors"
	"sync"

	"github.com/klauspost/compress/zstd"
)

const (
	MinCompressBytes = 256

	MaxDecompressedBytes = 32 << 20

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

func isPreCompressed(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	switch {
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return true
	case b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47:
		return true
	case b[0] == 0x50 && b[1] == 0x4B && b[2] == 0x03 && b[3] == 0x04:
		return true
	case b[0] == 0x1F && b[1] == 0x8B:
		return true
	case b[0] == 0x28 && b[1] == 0xB5 && b[2] == 0x2F && b[3] == 0xFD:
		return true
	case len(b) >= 12 && bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return true
	}
	return false
}

func CompressIfBeneficial(raw []byte) (out []byte, compressed bool) {
	if len(raw) < MinCompressBytes || isPreCompressed(raw) {
		return raw, false
	}
	initZstd()
	enc := zstdEnc.EncodeAll(raw, make([]byte, 0, len(raw)/2))

	if len(enc) >= (len(raw)*9)/10 {
		return raw, false
	}
	return enc, true
}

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
