package deployment

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

const (
	embeddedMagic  = "NODUNOCFG1"
	maxTrailerJSON = 16 << 10
)

type EmbeddedConfig struct {
	Server         string `json:"server"`
	Token          string `json:"token"`
	Version        string `json:"version,omitempty"`
	ProfileID      int64  `json:"profile_id,omitempty"`
	ProfileVersion int    `json:"profile_version,omitempty"`
	InstallID      string `json:"install_id,omitempty"`
}

func WriteEmbeddedConfig(srcPath, dstPath string, cfg EmbeddedConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > maxTrailerJSON {
		return fmt.Errorf("embedded config size out of range: %d", len(raw))
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer dst.Close()
	srcInfo, err := src.Stat()
	if err != nil {
		return err
	}
	dstInfo, err := dst.Stat()
	if err != nil {
		return err
	}
	if os.SameFile(srcInfo, dstInfo) {
		return fmt.Errorf("installer source and destination must be different files")
	}
	if err := dst.Truncate(0); err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(raw)))
	if _, err := dst.Write(raw); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	if _, err := dst.Write(lenBuf[:]); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	if _, err := dst.Write([]byte(embeddedMagic)); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	return dst.Close()
}

func ReadEmbeddedConfig(exePath string) (EmbeddedConfig, bool) {
	var cfg EmbeddedConfig
	f, err := os.Open(exePath)
	if err != nil {
		return cfg, false
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return cfg, false
	}
	trailerTail := int64(4 + len(embeddedMagic))
	if st.Size() <= trailerTail {
		return cfg, false
	}
	tail := make([]byte, trailerTail)
	if _, err := f.ReadAt(tail, st.Size()-trailerTail); err != nil {
		return cfg, false
	}
	if !bytes.Equal(tail[4:], []byte(embeddedMagic)) {
		return cfg, false
	}
	n := int64(binary.BigEndian.Uint32(tail[:4]))
	if n <= 0 || n > maxTrailerJSON || st.Size() < trailerTail+n {
		return cfg, false
	}
	raw := make([]byte, n)
	if _, err := f.ReadAt(raw, st.Size()-trailerTail-n); err != nil {
		return cfg, false
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, false
	}
	if cfg.Server == "" && cfg.Token == "" {
		return cfg, false
	}
	return cfg, true
}
