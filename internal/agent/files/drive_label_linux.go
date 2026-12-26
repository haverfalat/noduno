//go:build linux

package files

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func VolumeLabel(mount string) string {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return ""
	}
	want := filepath.Clean(mount)
	dev := ""
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Clean(unescapeLabel(fields[1])) == want {
			dev = fields[0]
			break
		}
	}
	if dev == "" {
		return ""
	}
	target, err := filepath.EvalSymlinks(dev)
	if err != nil {
		target = dev
	}
	entries, err := os.ReadDir("/dev/disk/by-label")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		resolved, err := filepath.EvalSymlinks(filepath.Join("/dev/disk/by-label", e.Name()))
		if err == nil && resolved == target {
			return unescapeLabel(e.Name())
		}
	}
	return ""
}

func unescapeLabel(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		} else if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return strings.TrimSpace(b.String())
}
