//go:build darwin && cgo

package media

import (
	"strconv"
	"strings"
)

func parseDarwinCastSources(raw string) []CastSource {
	var out []CastSource
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if parts := strings.SplitN(line, "\t", 2); len(parts) == 2 && parts[0] != "" {
			out = append(out, CastSource{ID: parts[0], Label: parts[1]})
		}
	}
	if len(out) == 0 {
		return []CastSource{{ID: "display:0", Label: "Primary Display"}}
	}
	return out
}

func darwinCastSourceTarget(sourceID string) (int, uint32) {
	isWin := 0
	var target uint32
	if strings.HasPrefix(sourceID, "window:") {
		isWin = 1
		v, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "window:"), 10, 32)
		target = uint32(v)
	} else if strings.HasPrefix(sourceID, "display:") {
		v, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "display:"), 10, 32)
		target = uint32(v)
	}
	return isWin, target
}
