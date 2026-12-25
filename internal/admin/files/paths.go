package files

import (
	"fmt"
	"strings"
)

func RemoteJoin(parent, name string) string {
	sep := "/"
	if strings.Contains(parent, "\\") {
		sep = "\\"
	}
	return strings.TrimRight(parent, "/\\") + sep + name
}
func RemoteBaseName(path string) string {
	path = strings.TrimRight(path, "/\\")
	return path[strings.LastIndexAny(path, "/\\")+1:]
}

func RemoteParent(path string) string {
	trimmed := strings.TrimRight(path, "/\\")
	if len(trimmed) == 2 && trimmed[1] == ':' {
		return ""
	}
	index := strings.LastIndexAny(trimmed, "/\\")
	if index < 0 {
		return ""
	}
	if index == 0 {
		return "/"
	}
	if index == 2 && trimmed[1] == ':' {
		return trimmed[:3]
	}
	return trimmed[:index]
}

func TransferSize(bytes int64) string {
	for _, unit := range []struct {
		name string
		size int64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}} {
		if bytes >= unit.size {
			return fmt.Sprintf("%.1f %s", float64(bytes)/float64(unit.size), unit.name)
		}
	}
	return fmt.Sprintf("%d B", bytes)
}
