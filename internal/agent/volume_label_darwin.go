//go:build darwin

package agent

import (
	"os"
	"path/filepath"
	"strings"
)

func volumeLabel(mount string) string {
	clean := filepath.Clean(mount)
	if strings.HasPrefix(clean, "/Volumes/") {
		return strings.TrimSpace(filepath.Base(clean))
	}
	if clean == "/" {
		entries, err := os.ReadDir("/Volumes")
		if err != nil {
			return ""
		}
		for _, e := range entries {
			full := filepath.Join("/Volumes", e.Name())
			if target, err := os.Readlink(full); err == nil && filepath.Clean(target) == "/" {
				return strings.TrimSpace(e.Name())
			}
		}
	}
	return ""
}
