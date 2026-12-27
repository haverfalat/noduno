package agent

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func cleanupStaleTempFiles() {
	tmp := os.TempDir()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	for _, e := range entries {
		name := e.Name()
		match := strings.HasPrefix(name, "noduno-cam-") ||
			strings.HasPrefix(name, "noduno-mac-media-") ||
			strings.HasPrefix(name, "noduno-install-") ||
			strings.HasPrefix(name, "noduno-media-") ||
			strings.HasPrefix(name, "noduno-spectacle-") ||
			strings.HasPrefix(name, "noduno-gnome-") ||
			strings.HasPrefix(name, "noduno-x11-") ||
			strings.HasPrefix(name, "noduno-prof-") ||
			strings.HasPrefix(name, "noduno-admin-inst-") ||
			strings.HasPrefix(name, "noduno-rdp-") ||
			(strings.HasPrefix(name, "noduno-") && strings.HasSuffix(name, ".zip"))
		if !match {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(tmp, name))
	}
}
