package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

func cachedTokenPath(server string) string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	sum := sha256.Sum256([]byte(strings.TrimRight(strings.ToLower(server), "/")))
	return filepath.Join(dir, "noduno", "agent-"+hex.EncodeToString(sum[:6])+".token")
}

func loadCachedToken(server string) string {
	b, err := os.ReadFile(cachedTokenPath(server))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func saveCachedToken(server, token string) {
	p := cachedTokenPath(server)
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		_ = os.WriteFile(p, []byte(token), 0o600)
	}
}
