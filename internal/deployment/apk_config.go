package deployment

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

const (
	apkSigBlockMagic   = "APK Sig Block 42"
	apkNodunoBlockID   = uint32(0x4E4F4455) // "NODU"
	zipEOCDSignature   = uint32(0x06054b50)
	zipMinEOCDSize     = 22
	zipMaxCommentBytes = 65535
)

var ErrNoAPKSigningBlock = errors.New("apk has no v2/v3 signing block")

// WriteAPKEmbeddedConfig stamps an EmbeddedConfig JSON payload into a signed Android APK's
// APK Signing Block (ID 0x4E4F4455) without invalidating APK Signature Scheme v2/v3.
func WriteAPKEmbeddedConfig(srcPath, dstPath string, cfg EmbeddedConfig) error {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	stamped, err := StampAPKConfig(raw, cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(dstPath, stamped, 0o644)
}

// StampAPKConfig injects cfg into raw APK bytes inside the APK Signing Block and updates
// the Central Directory offset in the ZIP EOCD record.
func StampAPKConfig(raw []byte, cfg EmbeddedConfig) ([]byte, error) {
	eocdPos, cdOffset, err := findZipEOCD(raw)
	if err != nil {
		return nil, err
	}
	blockStart, pairsStart, pairsEnd, err := findAPKSigningBlock(raw, cdOffset)
	if err != nil {
		return nil, err
	}

	payload, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}

	// Copy existing pairs, replacing any previous Noduno config block.
	var newPairs bytes.Buffer
	pos := pairsStart
	for pos+12 <= pairsEnd {
		pairLen := binary.LittleEndian.Uint64(raw[pos : pos+8])
		if pairLen < 4 || pos+8+int(pairLen) > pairsEnd {
			return nil, fmt.Errorf("corrupt apk signing block pair at %d", pos)
		}
		id := binary.LittleEndian.Uint32(raw[pos+8 : pos+12])
		if id != apkNodunoBlockID {
			newPairs.Write(raw[pos : pos+8+int(pairLen)])
		}
		pos += 8 + int(pairLen)
	}

	// Append Noduno config pair.
	var hdr [12]byte
	binary.LittleEndian.PutUint64(hdr[0:8], uint64(4+len(payload)))
	binary.LittleEndian.PutUint32(hdr[8:12], apkNodunoBlockID)
	newPairs.Write(hdr[:])
	newPairs.Write(payload)

	newBlockSize := uint64(newPairs.Len() + 24) // pairs + trailing 8B size + 16B magic
	newCDOffset := blockStart + 8 + int(newBlockSize)
	if newCDOffset > 0xFFFFFFFF {
		return nil, fmt.Errorf("stamped apk exceeds 4GiB zip32 offset limit")
	}

	var out bytes.Buffer
	out.Grow(len(raw) + len(payload) + 32)
	// 1. ZIP entries before APK Signing Block
	out.Write(raw[:blockStart])
	// 2. Updated APK Signing Block
	var szBuf [8]byte
	binary.LittleEndian.PutUint64(szBuf[:], newBlockSize)
	out.Write(szBuf[:])
	out.Write(newPairs.Bytes())
	out.Write(szBuf[:])
	out.WriteString(apkSigBlockMagic)
	// 3. Central Directory + EOCD up to cdOffset field
	out.Write(raw[cdOffset : eocdPos+16])
	var cdBuf [4]byte
	binary.LittleEndian.PutUint32(cdBuf[:], uint32(newCDOffset))
	out.Write(cdBuf[:])
	// 4. Remainder of EOCD (comment length + comment)
	out.Write(raw[eocdPos+20:])
	return out.Bytes(), nil
}

// ReadAPKEmbeddedConfig extracts the Noduno EmbeddedConfig from APK bytes.
func ReadAPKEmbeddedConfig(raw []byte) (EmbeddedConfig, bool) {
	_, cdOffset, err := findZipEOCD(raw)
	if err != nil {
		return EmbeddedConfig{}, false
	}
	_, pairsStart, pairsEnd, err := findAPKSigningBlock(raw, cdOffset)
	if err != nil {
		return EmbeddedConfig{}, false
	}
	pos := pairsStart
	for pos+12 <= pairsEnd {
		pairLen := binary.LittleEndian.Uint64(raw[pos : pos+8])
		if pairLen < 4 || pos+8+int(pairLen) > pairsEnd {
			return EmbeddedConfig{}, false
		}
		id := binary.LittleEndian.Uint32(raw[pos+8 : pos+12])
		if id == apkNodunoBlockID {
			var cfg EmbeddedConfig
			if json.Unmarshal(raw[pos+12:pos+8+int(pairLen)], &cfg) == nil && cfg.Server != "" {
				return cfg, true
			}
			return EmbeddedConfig{}, false
		}
		pos += 8 + int(pairLen)
	}
	return EmbeddedConfig{}, false
}

func findZipEOCD(raw []byte) (eocdPos int, cdOffset int, err error) {
	if len(raw) < zipMinEOCDSize {
		return 0, 0, fmt.Errorf("file too small to be an apk")
	}
	minPos := len(raw) - zipMinEOCDSize - zipMaxCommentBytes
	if minPos < 0 {
		minPos = 0
	}
	for i := len(raw) - zipMinEOCDSize; i >= minPos; i-- {
		if binary.LittleEndian.Uint32(raw[i:i+4]) == zipEOCDSignature {
			commentLen := int(binary.LittleEndian.Uint16(raw[i+20 : i+22]))
			if i+zipMinEOCDSize+commentLen == len(raw) {
				cdOff := int(binary.LittleEndian.Uint32(raw[i+16 : i+20]))
				if cdOff <= 0 || cdOff > i {
					return 0, 0, fmt.Errorf("invalid central directory offset %d", cdOff)
				}
				return i, cdOff, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("zip EOCD record not found")
}

func findAPKSigningBlock(raw []byte, cdOffset int) (blockStart, pairsStart, pairsEnd int, err error) {
	if cdOffset < 32 {
		return 0, 0, 0, ErrNoAPKSigningBlock
	}
	if string(raw[cdOffset-16:cdOffset]) != apkSigBlockMagic {
		return 0, 0, 0, ErrNoAPKSigningBlock
	}
	tailSize := binary.LittleEndian.Uint64(raw[cdOffset-24 : cdOffset-16])
	if tailSize < 24 || int(tailSize)+8 > cdOffset {
		return 0, 0, 0, ErrNoAPKSigningBlock
	}
	blockStart = cdOffset - int(tailSize) - 8
	headSize := binary.LittleEndian.Uint64(raw[blockStart : blockStart+8])
	if headSize != tailSize {
		return 0, 0, 0, ErrNoAPKSigningBlock
	}
	return blockStart, blockStart + 8, cdOffset - 24, nil
}
