package deployment

import (
	"os"
	"path/filepath"
	"strings"
)

func pruneOldReleases(root string, st State) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	keep := map[string]bool{
		st.Active:   true,
		st.Previous: true,
		st.Pending:  true,
	}
	ext := extension()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if keep[name] {
			continue
		}
		if strings.HasPrefix(name, ".download-") {
			_ = os.Remove(filepath.Join(root, name))
			continue
		}
		if strings.HasPrefix(name, "health-") {
			base := strings.TrimSuffix(strings.TrimPrefix(name, "health-"), ".running")
			if !keep[base] {
				_ = os.Remove(filepath.Join(root, name))
			}
			continue
		}
		if ext != "" && !strings.HasSuffix(name, ext) {
			continue
		}
		hexPart := strings.TrimSuffix(name, ext)
		if len(hexPart) == 64 && isHexString(hexPart) {
			_ = os.Remove(filepath.Join(root, name))
		}
	}
}

func isHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
